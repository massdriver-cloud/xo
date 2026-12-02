package compliance_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"xo/src/attestation/compliance"
)

func TestFromSARIF_Checkov(t *testing.T) {
	report, err := os.ReadFile("testdata/checkov.sarif")
	if err != nil {
		t.Fatal(err)
	}
	p, err := compliance.FromSARIF(report)
	if err != nil {
		t.Fatal(err)
	}
	if want := []compliance.Scanner{{Name: "checkov", Version: "3.2.0"}}; !reflect.DeepEqual(p.Scanners, want) {
		t.Errorf("Scanners = %+v, want %+v", p.Scanners, want)
	}
	if want := (compliance.Summary{Failed: 1, Level: compliance.Level{Error: 1}}); p.Summary != want {
		t.Errorf("Summary = %+v, want %+v", p.Summary, want)
	}
	if !bytes.Equal(p.Results, report) {
		t.Error("Results is not the report as given")
	}
}

func TestFromSARIF_Counts(t *testing.T) {
	report := `{"version":"2.1.0","runs":[
		{"tool":{"driver":{"name":"a","version":"1","semanticVersion":"1.0.0"}},"results":[
			{"kind":"pass"},
			{"kind":"pass","level":"none"},
			{"level":"error"},
			{"kind":"fail","level":"note"},
			{},
			{"level":"error","suppressions":[{"status":"accepted"}]},
			{"level":"error","suppressions":[{"status":"rejected"}]},
			{"kind":"notApplicable"},
			{"kind":"review"}
		]},
		{"tool":{"driver":{"name":"b"}},"results":[{"level":"warning"}]}
	]}`
	p, err := compliance.FromSARIF([]byte(report))
	if err != nil {
		t.Fatal(err)
	}
	want := compliance.Summary{Passed: 2, Failed: 5, Skipped: 3, Level: compliance.Level{Error: 2, Warning: 2, Note: 1}}
	if p.Summary != want {
		t.Errorf("Summary = %+v, want %+v", p.Summary, want)
	}
	if len(p.Scanners) != 2 || p.Scanners[0].Version != "1.0.0" || p.Scanners[1].Name != "b" {
		t.Errorf("Scanners = %+v", p.Scanners)
	}
}

func TestFromSARIF_Invalid(t *testing.T) {
	for name, report := range map[string]string{
		"not JSON":      `{`,
		"wrong version": `{"version":"2.0.0","runs":[{}]}`,
		"no runs":       `{"version":"2.1.0","runs":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := compliance.FromSARIF([]byte(report)); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestPredicateJSON_KeepsReport(t *testing.T) {
	report := []byte(`{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov"}},"results":[]}]}`)
	p, err := compliance.FromSARIF(report)
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Results json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoded.Results, report) {
		t.Errorf("results = %s, want %s", decoded.Results, report)
	}
}
