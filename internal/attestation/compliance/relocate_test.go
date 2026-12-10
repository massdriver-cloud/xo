package compliance_test

import (
	"os"
	"path/filepath"
	"testing"

	"xo/internal/attestation/compliance"
)

func TestRelocate(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "chart")
	for _, f := range []string{"template.bicep", "templates/role.yaml"} {
		path := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	p, err := compliance.FromCheckovJSON([]byte(`{"check_type":"helm","results":{"failed_checks":[` +
		`{"check_id":"CKV_1","check_name":"a","check_result":{"result":"FAILED"},"repo_file_path":"/template.bicep"},` +
		`{"check_id":"CKV_2","check_name":"b","check_result":{"result":"FAILED"},"repo_file_path":"/k8s-token/templates/role.yaml"},` +
		`{"check_id":"CKV_3","check_name":"c","check_result":{"result":"FAILED"},"repo_file_path":"/tfplan.json"},` +
		`{"check_id":"CKV_4","check_name":"d","check_result":{"result":"FAILED"}}]},"summary":{"checkov_version":"3.2.530"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Relocate(dir, root); err != nil {
		t.Fatal(err)
	}

	want := []string{"chart/template.bicep", "chart/templates/role.yaml", "chart/tfplan.json", ""}
	for i, r := range p.Results.Runs[0].Results {
		got := ""
		if len(r.Locations) > 0 && r.Locations[0].PhysicalLocation != nil {
			got = r.Locations[0].PhysicalLocation.ArtifactLocation.URI
		}
		if got != want[i] {
			t.Errorf("result %d at %q, want %q", i, got, want[i])
		}
	}
}
