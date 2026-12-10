package compliance_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"xo/internal/attestation/compliance"
)

func TestFromCheckovJSON(t *testing.T) {
	data, err := os.ReadFile("testdata/checkov.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := compliance.FromCheckovJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if want := []compliance.Scanner{{Name: "Checkov", Version: "3.2.0", Source: "checkov-json"}}; !reflect.DeepEqual(p.Scanners, want) {
		t.Errorf("Scanners = %+v, want %+v", p.Scanners, want)
	}
	if want := (compliance.Summary{Passed: 1, Failed: 2, Skipped: 1, Level: compliance.Level{Error: 1, Warning: 1}}); p.Summary != want {
		t.Errorf("Summary = %+v, want %+v", p.Summary, want)
	}

	got, err := json.Marshal(p.Results)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"Checkov","version":"3.2.0","rules":[` +
		`{"id":"CKV_AWS_157"},` +
		`{"id":"CKV_AWS_293","helpUri":"https://docs.prismacloud.io/en/enterprise-edition/policy-reference/aws-policies/aws-general-policies/bc-aws-293","properties":{"security-severity":"6.9"}},` +
		`{"id":"CKV_AWS_118"},` +
		`{"id":"CKV_AWS_16","helpUri":"https://docs.prismacloud.io/en/enterprise-edition/policy-reference/aws-policies/aws-general-policies/general-4"}]}},"results":[` +
		`{"ruleId":"CKV_AWS_157","kind":"fail","level":"error","message":{"text":"Ensure that RDS instances have Multi-AZ enabled"},` +
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"src/main.tf"},"region":{"startLine":38,"endLine":45}},` +
		`"logicalLocations":[{"fullyQualifiedName":"aws_db_instance.main","kind":"resource"}]}]},` +
		`{"ruleId":"CKV_AWS_293","kind":"fail","level":"warning","message":{"text":"Deletion protection is off"},` +
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"src/my%20module/db.tf"},"region":{"startLine":1}},` +
		`"logicalLocations":[{"fullyQualifiedName":"module.db.aws_db_instance.this[0]","kind":"resource"}]}]},` +
		`{"ruleId":"CKV_AWS_118","kind":"fail","level":"warning","message":{"text":"Ensure that enhanced monitoring is enabled for Amazon RDS instances"},` +
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"src/main.tf"},"region":{"startLine":38,"endLine":45}},` +
		`"logicalLocations":[{"fullyQualifiedName":"aws_db_instance.main","kind":"resource"}]}],"suppressions":[{"kind":"inSource"}]},` +
		`{"ruleId":"CKV_AWS_16","kind":"pass","level":"none","message":{"text":"Ensure all data stored in the RDS is securely encrypted at rest"},` +
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"src/main.tf"},"region":{"startLine":38,"endLine":45}},` +
		`"logicalLocations":[{"fullyQualifiedName":"aws_db_instance.main","kind":"resource"}]}]}]}]}`
	if string(got) != want {
		t.Errorf("SARIF:\ngot  %s\nwant %s", got, want)
	}
	for _, leaked := range []string{"hunter2", "platform team", "tfplan.json"} {
		if strings.Contains(string(got), leaked) {
			t.Errorf("SARIF holds %q", leaked)
		}
	}
}

func TestFromCheckovJSON_Shapes(t *testing.T) {
	for name, tc := range map[string]struct {
		data    string
		summary compliance.Summary
		version string
	}{
		"nothing scanned": {
			data:    `{"passed":0,"failed":0,"skipped":0,"parsing_errors":0,"resource_count":0,"checkov_version":"3.2.1"}`,
			version: "3.2.1",
		},
		"quiet": {
			data:    `{"check_type":"helm","results":{"failed_checks":[{"check_id":"CKV_K8S_8","check_name":"Liveness probe","check_result":{"result":"FAILED"},"repo_file_path":"/templates/deployment.yaml","file_line_range":[1,20]}]},"summary":{"checkov_version":"3.2.1"}}`,
			summary: compliance.Summary{Failed: 1, Level: compliance.Level{Error: 1}},
			version: "3.2.1",
		},
		"several frameworks": {
			data: `[{"check_type":"kubernetes","results":{"passed_checks":[{"check_id":"CKV_K8S_1","check_name":"a","check_result":{"result":"PASSED"}}]},"summary":{"checkov_version":"3.2.1"}},` +
				`{"check_type":"secrets","results":{"failed_checks":[{"check_id":"CKV_SECRET_2","check_name":"b","check_result":{"result":"FAILED"},"severity":"HIGH"}]},"summary":{"checkov_version":"3.2.1"}}]`,
			summary: compliance.Summary{Passed: 1, Failed: 1, Level: compliance.Level{Error: 1}},
			version: "3.2.1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := compliance.FromCheckovJSON([]byte(tc.data))
			if err != nil {
				t.Fatal(err)
			}
			if p.Summary != tc.summary {
				t.Errorf("Summary = %+v, want %+v", p.Summary, tc.summary)
			}
			if p.Scanners[0].Version != tc.version {
				t.Errorf("version = %q, want %q", p.Scanners[0].Version, tc.version)
			}
		})
	}
}

func TestFromCheckovJSON_Invalid(t *testing.T) {
	if _, err := compliance.FromCheckovJSON([]byte(`{`)); err == nil {
		t.Error("want an error")
	}
}
