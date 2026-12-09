package attestation_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	attest "xo/internal/attestation"
	"xo/internal/commands/attestation"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/require"
)

type fakeAPI struct {
	subjectErr error
	pushErr    error
	// block makes Push wait until its context is done.
	block  bool
	pushed []*attest.Statement
}

func (f *fakeAPI) Subject(_ context.Context, step string) (attest.ResourceDescriptor, error) {
	if f.subjectErr != nil {
		return attest.ResourceDescriptor{}, f.subjectErr
	}
	return attest.ResourceDescriptor{Name: "acme/d1/" + step, Digest: map[string]string{"sha256": "ab12"}}, nil
}

func (f *fakeAPI) Push(ctx context.Context, _ string, stmt *attest.Statement) (string, error) {
	if f.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	if f.pushErr != nil {
		return "", f.pushErr
	}
	f.pushed = append(f.pushed, stmt)
	return "sha256:cd34", nil
}

func (f *fakeAPI) newAPI() (attestation.API, error) { return f, nil }

func options() attestation.Options {
	return attestation.Options{Step: "src", Timeout: 30 * time.Second}
}

// stepDir returns a step directory, src, in a new bundle.
func stepDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "src")
	require.NoError(t, os.Mkdir(dir, 0o755))
	return dir
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// captureLogs returns what the global logger writes during the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Logger
	log.Logger = zerolog.New(&buf).Level(zerolog.InfoLevel)
	t.Cleanup(func() { log.Logger = prev })
	return &buf
}

// predicate decodes the predicate of the one statement pushed.
func predicate(t *testing.T, api *fakeAPI, v any) {
	t.Helper()
	require.Len(t, api.pushed, 1)
	raw, err := json.Marshal(api.pushed[0].Predicate)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, v))
}

func TestRunInventory(t *testing.T) {
	logs := captureLogs(t)
	api := &fakeAPI{}
	show := writeFile(t, `{"values":{"root_module":{"resources":[{"address":"aws_s3_bucket.logs","mode":"managed","type":"aws_s3_bucket","name":"logs",`+
		`"provider_name":"registry.opentofu.org/hashicorp/aws","values":{"id":"logs","arn":"arn:aws:s3:::logs"}}]}}}`)

	err := attestation.RunInventory(t.Context(), api.newAPI, attestation.InventoryOptions{
		Options: options(), Tool: "opentofu", ToolVersion: "1.10.6", Input: show,
	})
	require.NoError(t, err)

	stmt := api.pushed[0]
	require.Equal(t, "https://cyclonedx.org/bom", stmt.PredicateType)
	require.Equal(t, "acme/d1/src", stmt.Subject[0].Name)
	var bom struct {
		Metadata struct {
			Tools struct {
				Components []map[string]string `json:"components"`
			} `json:"tools"`
		} `json:"metadata"`
		Components []map[string]any `json:"components"`
	}
	predicate(t, api, &bom)
	require.Equal(t, []map[string]string{{"type": "application", "name": "opentofu", "version": "1.10.6"}}, bom.Metadata.Tools.Components)
	require.Len(t, bom.Components, 1)
	require.Equal(t, "arn:aws:s3:::logs", bom.Components[0]["bom-ref"])
	require.Contains(t, logs.String(), `"message":"Inventory attested: 1 resource"`)
}

func TestRunInventory_UnknownTool(t *testing.T) {
	api := &fakeAPI{}
	err := attestation.RunInventory(t.Context(), api.newAPI, attestation.InventoryOptions{Options: options(), Tool: "pulumi", Input: writeFile(t, `{}`)})
	require.ErrorContains(t, err, "unsupported tool")
	require.Empty(t, api.pushed)
}

func TestRunCompliance_Pruned(t *testing.T) {
	logs := captureLogs(t)
	api := &fakeAPI{}
	report := writeFile(t, `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov","version":"3.2.0"}},"results":[{"ruleId":"CKV_AWS_157","level":"error","message":{"text":"not multi-AZ"},`+
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"main.tf"},"region":{"startLine":3,"snippet":{"text":"password = hunter2"}}}}]}]}]}`)

	require.NoError(t, attestation.RunCompliance(t.Context(), api.newAPI, attestation.ComplianceOptions{Options: options(), Format: "sarif", Input: report, Dir: stepDir(t)}))

	require.Equal(t, "https://massdriver.cloud/attestations/compliance/v1", api.pushed[0].PredicateType)
	var p struct {
		Summary map[string]any  `json:"summary"`
		Results json.RawMessage `json:"results"`
	}
	predicate(t, api, &p)
	require.Equal(t, float64(1), p.Summary["failed"])
	require.JSONEq(t, `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov","version":"3.2.0"}},"results":[{"ruleId":"CKV_AWS_157","kind":"fail","level":"error","message":{"text":"not multi-AZ"},`+
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"src/main.tf"},"region":{"startLine":3}}}]}]}]}`, string(p.Results))
	require.Contains(t, logs.String(), `"message":"Compliance attested: 0 passed, 1 failed, 0 skipped"`)
}

func TestRunCompliance_Checkov(t *testing.T) {
	api := &fakeAPI{}
	report := writeFile(t, `{"check_type":"terraform_plan","results":{`+
		`"passed_checks":[{"check_id":"CKV_AWS_16","check_name":"encrypted","check_result":{"result":"PASSED"},"repo_file_path":"/main.tf","file_line_range":[1,4]}],`+
		`"failed_checks":[{"check_id":"CKV_AWS_157","check_name":"multi-AZ","check_result":{"result":"FAILED"},"repo_file_path":"/main.tf","file_line_range":[1,4]}],`+
		`"skipped_checks":[]},"summary":{"checkov_version":"3.2.0"}}`)

	require.NoError(t, attestation.RunCompliance(t.Context(), api.newAPI, attestation.ComplianceOptions{Options: options(), Format: "checkov", Input: report, Dir: stepDir(t)}))

	var p struct {
		Scanners []map[string]string `json:"scanners"`
		Summary  map[string]any      `json:"summary"`
	}
	predicate(t, api, &p)
	require.Equal(t, []map[string]string{{"name": "Checkov", "version": "3.2.0", "source": "checkov-json"}}, p.Scanners)
	require.Equal(t, float64(1), p.Summary["passed"])
	require.Equal(t, float64(1), p.Summary["failed"])
}

func TestRunCompliance_LocatesTerraform(t *testing.T) {
	api := &fakeAPI{}
	dir := stepDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte("resource \"aws_s3_bucket\" \"logs\" {\n  bucket = \"logs\"\n}\n"), 0o600))
	report := writeFile(t, `{"check_type":"terraform_plan","results":{"failed_checks":[`+
		`{"check_id":"CKV_AWS_18","check_name":"access logging","check_result":{"result":"FAILED"},"repo_file_path":"/tfplan.json","file_line_range":[40,60],"resource_address":"aws_s3_bucket.logs"},`+
		`{"check_id":"CKV_AWS_41","check_name":"no hardcoded keys","check_result":{"result":"FAILED"},"repo_file_path":"/tfplan.json","file_line_range":[1,9],"resource_address":"aws.default"}`+
		`]},"summary":{"checkov_version":"3.2.0"}}`)

	require.NoError(t, attestation.RunCompliance(t.Context(), api.newAPI, attestation.ComplianceOptions{Options: options(), Format: "checkov", Input: report, Dir: dir}))

	var p struct {
		Results struct {
			Runs []struct {
				Results []struct {
					Locations []struct {
						PhysicalLocation struct {
							ArtifactLocation struct {
								URI string `json:"uri"`
							} `json:"artifactLocation"`
							Region struct {
								StartLine int `json:"startLine"`
								EndLine   int `json:"endLine"`
							} `json:"region"`
						} `json:"physicalLocation"`
					} `json:"locations"`
				} `json:"results"`
			} `json:"runs"`
		} `json:"results"`
	}
	predicate(t, api, &p)
	var got []string
	for _, r := range p.Results.Runs[0].Results {
		pl := r.Locations[0].PhysicalLocation
		got = append(got, fmt.Sprintf("%s:%d-%d", pl.ArtifactLocation.URI, pl.Region.StartLine, pl.Region.EndLine))
	}
	require.Equal(t, []string{"src/main.tf:1-3", "src/tfplan.json:1-9"}, got)
}

func TestRunCompliance_InvalidInput(t *testing.T) {
	for name, opts := range map[string]attestation.ComplianceOptions{
		"no step":        {Options: attestation.Options{Timeout: time.Second}, Format: "sarif", Input: writeFile(t, `{"version":"2.1.0","runs":[{}]}`)},
		"unknown format": {Options: options(), Format: "trivy", Input: writeFile(t, `{}`)},
		"bad report":     {Options: options(), Format: "sarif", Input: writeFile(t, `{"version":"1.0.0","runs":[]}`)},
		"missing file":   {Options: options(), Format: "sarif", Input: filepath.Join(t.TempDir(), "nope.json")},
	} {
		t.Run(name, func(t *testing.T) {
			api := &fakeAPI{}
			require.Error(t, attestation.RunCompliance(t.Context(), api.newAPI, opts))
			require.Empty(t, api.pushed)
		})
	}
}

func TestRunCompliance_PublishFailureWarns(t *testing.T) {
	report := writeFile(t, `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov"}},"results":[]}]}`)
	unreachable := errors.New("401 Unauthorized")
	for name, newAPI := range map[string]func() (attestation.API, error){
		"no client":     func() (attestation.API, error) { return nil, errors.New("MASSDRIVER_URL is required") },
		"no subject":    (&fakeAPI{subjectErr: unreachable}).newAPI,
		"push rejected": (&fakeAPI{pushErr: unreachable}).newAPI,
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			require.NoError(t, attestation.RunCompliance(t.Context(), newAPI, attestation.ComplianceOptions{Options: options(), Format: "sarif", Input: report, Dir: stepDir(t)}))
			require.Contains(t, logs.String(), `"message":"Compliance attestation skipped"`)
			require.NotContains(t, logs.String(), "attested")
		})
	}
}

func TestRunCompliance_PublishTimeoutWarns(t *testing.T) {
	api := &fakeAPI{block: true}
	report := writeFile(t, `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov"}},"results":[]}]}`)
	opts := attestation.ComplianceOptions{Options: attestation.Options{Step: "src", Timeout: 50 * time.Millisecond}, Format: "sarif", Input: report, Dir: stepDir(t)}

	start := time.Now()
	require.NoError(t, attestation.RunCompliance(t.Context(), api.newAPI, opts))
	require.Less(t, time.Since(start), 5*time.Second)
}
