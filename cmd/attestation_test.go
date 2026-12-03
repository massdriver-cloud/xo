package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/require"
)

// fakeRegistry serves a step manifest at `latest` and records pushed blobs
// and manifests.
type fakeRegistry struct {
	mu        sync.Mutex
	subject   []byte
	blobs     map[string][]byte
	manifests map[string][]byte
	// status, when set, answers every request, and pushStatus every push.
	status     int
	pushStatus int
	// noDigestHeader leaves out Docker-Content-Digest, which registries need
	// not send.
	noDigestHeader bool
}

func (f *fakeRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := strings.TrimPrefix(r.URL.Path, "/v2/")
	switch {
	case f.status != 0:
		w.WriteHeader(f.status)
	case f.pushStatus != 0 && r.Method != http.MethodGet && r.Method != http.MethodHead:
		w.WriteHeader(f.pushStatus)
	case strings.HasSuffix(p, "/manifests/latest"):
		w.Header().Set("Content-Type", ocispec.MediaTypeImageManifest)
		if !f.noDigestHeader {
			w.Header().Set("Docker-Content-Digest", digest.FromBytes(f.subject).String())
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(f.subject)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(f.subject)
		}
	case strings.Contains(p, "/blobs/uploads/") && r.Method == http.MethodPost:
		w.Header().Set("Location", r.URL.Path+"session")
		w.WriteHeader(http.StatusAccepted)
	case strings.Contains(p, "/blobs/uploads/") && r.Method == http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		f.blobs[r.URL.Query().Get("digest")] = body
		w.WriteHeader(http.StatusCreated)
	case strings.Contains(p, "/manifests/") && r.Method == http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		repo, ref, _ := strings.Cut(p, "/manifests/")
		f.manifests[repo+"@"+ref] = body
		if !f.noDigestHeader {
			w.Header().Set("Docker-Content-Digest", digest.FromBytes(body).String())
		}
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func setupAttestation(t *testing.T) *fakeRegistry {
	t.Helper()
	reg := &fakeRegistry{
		subject:   []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json"}`),
		blobs:     map[string][]byte{},
		manifests: map[string][]byte{},
	}
	srv := httptest.NewServer(reg)
	t.Cleanup(srv.Close)
	for k, v := range map[string]string{
		"MASSDRIVER_URL":               srv.URL,
		"MASSDRIVER_ORGANIZATION_ID":   "acme",
		"MASSDRIVER_DEPLOYMENT_ID":     "7f3c9a2e-5b1d-4c8e-9a0f-2d6e8b4c1a37",
		"MASSDRIVER_TOKEN":             "token",
		"MASSDRIVER_BUNDLE_NAME":       "aws-rds",
		"MASSDRIVER_BUNDLE_VERSION":    "1.4.0",
		"MASSDRIVER_DEPLOYMENT_ACTION": "provision",
		"MASSDRIVER_INSTANCE_ID":       "ecomm-prod-database",
		"MASSDRIVER_API_KEY":           "",
	} {
		t.Setenv(k, v)
	}
	t.Setenv("HOME", t.TempDir())
	require.NoError(t, attestationCmd.PersistentFlags().Set("timeout", "30s"))
	return reg
}

// pushedStatement returns the one statement pushed to the step repo, checking
// that its manifest is a referrer of the step manifest.
func pushedStatement(t *testing.T, reg *fakeRegistry, step string) map[string]any {
	t.Helper()
	require.Len(t, reg.manifests, 1)
	for ref, raw := range reg.manifests {
		require.True(t, strings.HasPrefix(ref, "acme/7f3c9a2e-5b1d-4c8e-9a0f-2d6e8b4c1a37/"+step+"@sha256:"), ref)
		var m ocispec.Manifest
		require.NoError(t, json.Unmarshal(raw, &m))
		require.Equal(t, digest.FromBytes(reg.subject), m.Subject.Digest)
		require.Len(t, m.Layers, 1)
		var stmt map[string]any
		require.NoError(t, json.Unmarshal(reg.blobs[m.Layers[0].Digest.String()], &stmt))
		return stmt
	}
	return nil
}

func TestAttestationInventory(t *testing.T) {
	reg := setupAttestation(t)
	show := writeTempFile(t, `{"values":{"root_module":{"resources":[{"address":"aws_s3_bucket.logs","mode":"managed","type":"aws_s3_bucket","name":"logs","values":{"id":"logs","arn":"arn:aws:s3:::logs"}}]}}}`)

	rootCmd.SetArgs([]string{"attestation", "inventory", "--step", "src", "--output", "", "--tool", "opentofu", "--tool-version", "1.10.6", "--input", show})
	require.NoError(t, rootCmd.Execute())

	stmt := pushedStatement(t, reg, "src")
	require.Equal(t, "https://in-toto.io/Statement/v1", stmt["_type"])
	require.Equal(t, "https://cyclonedx.org/bom", stmt["predicateType"])
	subject := stmt["subject"].([]any)[0].(map[string]any)
	require.Equal(t, "acme/7f3c9a2e-5b1d-4c8e-9a0f-2d6e8b4c1a37/src", subject["name"])
	require.Equal(t, map[string]any{"sha256": strings.TrimPrefix(digest.FromBytes(reg.subject).String(), "sha256:")}, subject["digest"])

	predicate := stmt["predicate"].(map[string]any)
	require.Equal(t, "CycloneDX", predicate["bomFormat"])
	require.Equal(t, "1.6", predicate["specVersion"])
	tools := predicate["metadata"].(map[string]any)["tools"].(map[string]any)["components"]
	require.Equal(t, []any{map[string]any{"type": "application", "name": "opentofu", "version": "1.10.6"}}, tools)
	components := predicate["components"].([]any)
	require.Len(t, components, 1)
	component := components[0].(map[string]any)
	require.Equal(t, "arn:aws:s3:::logs", component["bom-ref"])
	require.Equal(t, "aws_s3_bucket.logs", component["name"])
	require.Len(t, component["hashes"], 1)
}

func TestAttestationCompliance_Output(t *testing.T) {
	reg := setupAttestation(t)
	report := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov","version":"3.2.0"}},"results":[{"ruleId":"CKV_AWS_157","level":"error","message":{"text":"not multi-AZ"},"locations":[{"physicalLocation":{"artifactLocation":{"uri":"main.tf"},"region":{"startLine":3,"snippet":{"text":"password = hunter2"}}}}]}]}]}`
	pruned := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov","version":"3.2.0"}},"results":[{"ruleId":"CKV_AWS_157","kind":"fail","level":"error","message":{"text":"not multi-AZ"},"locations":[{"physicalLocation":{"artifactLocation":{"uri":"main.tf"},"region":{"startLine":3}}}]}]}]}`
	sarif := writeTempFile(t, report)
	out := t.TempDir() + "/compliance.json"

	rootCmd.SetArgs([]string{"attestation", "compliance", "--step", "src", "--output", out, "--format", "sarif", "--input", sarif})
	require.NoError(t, rootCmd.Execute())
	require.Empty(t, reg.manifests, "--output must not push")

	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	var stmt struct {
		PredicateType string `json:"predicateType"`
		Predicate     struct {
			Summary map[string]any  `json:"summary"`
			Results json.RawMessage `json:"results"`
		} `json:"predicate"`
	}
	require.NoError(t, json.Unmarshal(raw, &stmt))
	require.Equal(t, "https://massdriver.cloud/attestations/compliance/v1", stmt.PredicateType)
	require.Equal(t, float64(1), stmt.Predicate.Summary["failed"])
	require.JSONEq(t, pruned, string(stmt.Predicate.Results))
}

func TestAttestation_RequiresStep(t *testing.T) {
	setupAttestation(t)
	sarif := writeTempFile(t, `{"version":"2.1.0","runs":[{}]}`)
	rootCmd.SetArgs([]string{"attestation", "compliance", "--step", "", "--output", "", "--format", "sarif", "--input", sarif})
	require.ErrorContains(t, rootCmd.Execute(), "a step is required")
}

func TestAttestation_PublishFailureWarns(t *testing.T) {
	sarif := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov"}},"results":[]}]}`
	for name, tc := range map[string]struct{ status, pushStatus int }{
		"no attestation repos": {status: http.StatusNotFound},
		"unauthorized":         {status: http.StatusUnauthorized},
		"push rejected":        {pushStatus: http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			reg := setupAttestation(t)
			reg.status, reg.pushStatus = tc.status, tc.pushStatus

			rootCmd.SetArgs([]string{"attestation", "compliance", "--step", "src", "--output", "", "--format", "sarif", "--input", writeTempFile(t, sarif)})
			require.NoError(t, rootCmd.Execute())
			require.Empty(t, reg.manifests)
		})
	}
}

func TestAttestation_OutputWithoutSubjectWarns(t *testing.T) {
	reg := setupAttestation(t)
	reg.status = http.StatusNotFound
	out := t.TempDir() + "/compliance.json"
	sarif := writeTempFile(t, `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov"}},"results":[]}]}`)

	rootCmd.SetArgs([]string{"attestation", "compliance", "--step", "src", "--output", out, "--format", "sarif", "--input", sarif})
	require.NoError(t, rootCmd.Execute())
	require.NoFileExists(t, out)
}

func TestAttestation_PublishTimeoutWarns(t *testing.T) {
	setupAttestation(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	t.Setenv("MASSDRIVER_URL", srv.URL)

	sarif := writeTempFile(t, `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov"}},"results":[]}]}`)
	rootCmd.SetArgs([]string{"attestation", "compliance", "--step", "src", "--output", "", "--timeout", "100ms", "--format", "sarif", "--input", sarif})
	start := time.Now()
	require.NoError(t, rootCmd.Execute())
	require.Less(t, time.Since(start), 5*time.Second)
}

func TestAttestation_BadReportFails(t *testing.T) {
	setupAttestation(t)
	sarif := writeTempFile(t, `{"version":"1.0.0","runs":[]}`)
	rootCmd.SetArgs([]string{"attestation", "compliance", "--step", "src", "--output", "", "--format", "sarif", "--input", sarif})
	require.Error(t, rootCmd.Execute())
}

func TestAttestationCompliance_Checkov(t *testing.T) {
	reg := setupAttestation(t)
	report := writeTempFile(t, `{"check_type":"terraform_plan","results":{`+
		`"passed_checks":[{"check_id":"CKV_AWS_16","check_name":"encrypted","check_result":{"result":"PASSED"},"repo_file_path":"/main.tf","file_line_range":[1,4]}],`+
		`"failed_checks":[{"check_id":"CKV_AWS_157","check_name":"multi-AZ","check_result":{"result":"FAILED"},"repo_file_path":"/main.tf","file_line_range":[1,4]}],`+
		`"skipped_checks":[]},"summary":{"checkov_version":"3.2.0"}}`)

	rootCmd.SetArgs([]string{"attestation", "compliance", "--step", "src", "--output", "", "--format", "checkov", "--input", report})
	require.NoError(t, rootCmd.Execute())

	stmt := pushedStatement(t, reg, "src")
	predicate := stmt["predicate"].(map[string]any)
	require.Equal(t, []any{map[string]any{"name": "Checkov", "version": "3.2.0", "source": "checkov-json"}}, predicate["scanners"])
	summary := predicate["summary"].(map[string]any)
	require.Equal(t, float64(1), summary["passed"])
	require.Equal(t, float64(1), summary["failed"])
}

func TestAttestationCompliance_UnknownFormat(t *testing.T) {
	setupAttestation(t)
	rootCmd.SetArgs([]string{"attestation", "compliance", "--step", "src", "--output", "", "--format", "trivy", "--input", writeTempFile(t, `{}`)})
	require.ErrorContains(t, rootCmd.Execute(), "unsupported format")
}

func TestAttestationInventory_NoDigestHeader(t *testing.T) {
	reg := setupAttestation(t)
	reg.noDigestHeader = true
	show := writeTempFile(t, `{"values":{"root_module":{"resources":[]}}}`)

	rootCmd.SetArgs([]string{"attestation", "inventory", "--step", "src", "--output", "", "--tool", "opentofu", "--input", show})
	require.NoError(t, rootCmd.Execute())

	stmt := pushedStatement(t, reg, "src")
	subject := stmt["subject"].([]any)[0].(map[string]any)
	require.Equal(t, map[string]any{"sha256": strings.TrimPrefix(digest.FromBytes(reg.subject).String(), "sha256:")}, subject["digest"])
}
