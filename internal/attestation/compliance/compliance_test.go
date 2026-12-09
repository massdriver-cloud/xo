package compliance_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"xo/internal/attestation/compliance"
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
	if want := []compliance.Scanner{{Name: "Checkov", Version: "3.2.0", Source: "sarif"}}; !reflect.DeepEqual(p.Scanners, want) {
		t.Errorf("Scanners = %+v, want %+v", p.Scanners, want)
	}
	if want := (compliance.Summary{Failed: 1, Skipped: 1, Level: compliance.Level{Error: 1}}); p.Summary != want {
		t.Errorf("Summary = %+v, want %+v", p.Summary, want)
	}

	got, err := json.Marshal(p.Results)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"Checkov","version":"3.2.0","rules":[` +
		`{"id":"CKV_AWS_157","helpUri":"https://docs.prismacloud.io/en/enterprise-edition/policy-reference/aws-policies/aws-general-policies/general-73"},` +
		`{"id":"CKV_AWS_16","properties":{"security-severity":"8.0"}}]}},"results":[` +
		`{"ruleId":"CKV_AWS_157","kind":"fail","level":"error","message":{"text":"Ensure that RDS instances have Multi-AZ enabled"},` +
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"src/main.tf"},"region":{"startLine":38,"endLine":45}},` +
		`"logicalLocations":[{"fullyQualifiedName":"aws_db_instance.main","kind":"resource"}]}]},` +
		`{"ruleId":"CKV_AWS_16","kind":"fail","level":"warning","message":{"text":"Ensure all data stored in the RDS is securely encrypted at rest"},` +
		`"locations":[{"physicalLocation":{"artifactLocation":{"uri":"src/main.tf"},"region":{"startLine":38,"endLine":45}}}],` +
		`"suppressions":[{"kind":"inSource"}]}]}]}`
	if string(got) != want {
		t.Errorf("pruned report:\ngot  %s\nwant %s", got, want)
	}
	if strings.Contains(string(got), "hunter2") || strings.Contains(string(got), "encrypted by the storage layer") {
		t.Error("pruned report keeps a snippet, attachment, or justification")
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
			{"level":"error","suppressions":[{"kind":"external","status":"accepted"}]},
			{"level":"error","suppressions":[{"kind":"inSource"}]},
			{"level":"error","suppressions":[{"kind":"external","status":"rejected"}]},
			{"level":"error","suppressions":[{"kind":"external","status":"underReview"}]},
			{"kind":"notApplicable"},
			{"kind":"informational"},
			{"kind":"review"},
			{"kind":"open"}
		]},
		{"tool":{"driver":{"name":"b"}},"results":[{"level":"warning"}]}
	]}`
	p, err := compliance.FromSARIF([]byte(report))
	if err != nil {
		t.Fatal(err)
	}
	want := compliance.Summary{Passed: 2, Failed: 6, Skipped: 6, Level: compliance.Level{Error: 3, Warning: 2, Note: 1}}
	if p.Summary != want {
		t.Errorf("Summary = %+v, want %+v", p.Summary, want)
	}
	if len(p.Scanners) != 2 || p.Scanners[0].Version != "1.0.0" || p.Scanners[1].Name != "b" {
		t.Errorf("Scanners = %+v", p.Scanners)
	}
	var outcomes []compliance.Outcome
	for _, r := range p.Results.Runs[0].Results {
		outcomes = append(outcomes, compliance.Classify(r))
	}
	wantOutcomes := []compliance.Outcome{"passed", "passed", "failed", "failed", "failed", "skipped", "skipped", "failed", "failed", "skipped", "skipped", "skipped", "skipped"}
	if !reflect.DeepEqual(outcomes, wantOutcomes) {
		t.Errorf("outcomes = %v, want %v", outcomes, wantOutcomes)
	}
}

func TestFromSARIF_EffectiveLevel(t *testing.T) {
	report := `{"version":"2.1.0","runs":[{
		"tool":{"driver":{"name":"s","rules":[
			{"id":"R0","defaultConfiguration":{"level":"error"}},
			{"id":"R1"},
			{"id":"R2","defaultConfiguration":{"level":"note"}}
		]}},
		"invocations":[{"ruleConfigurationOverrides":[{"descriptor":{"index":2},"configuration":{"level":"warning"}}]}],
		"results":[
			{"ruleId":"R0"},
			{"ruleIndex":0},
			{"rule":{"id":"R1"}},
			{"ruleId":"R2","provenance":{"invocationIndex":0}},
			{"ruleId":"R2"},
			{"ruleId":"unknown"},
			{"ruleId":"R0","kind":"pass"},
			{"ruleId":"R0","level":"note"}
		]
	}]}`
	p, err := compliance.FromSARIF([]byte(report))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range p.Results.Runs[0].Results {
		got = append(got, r.RuleID+":"+r.Kind+":"+r.Level)
	}
	want := []string{"R0:fail:error", "R0:fail:error", "R1:fail:warning", "R2:fail:warning", "R2:fail:note", "unknown:fail:warning", "R0:pass:none", "R0:fail:note"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestFromSARIF_SecuritySeverity(t *testing.T) {
	report := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"s"}},"results":[
		{"properties":{"security-severity":9.8,"other":"x"}},
		{"properties":{"security-severity":{"nested":"secret"}}},
		{"properties":{"other":"x"}}
	]}]}`
	p, err := compliance.FromSARIF([]byte(report))
	if err != nil {
		t.Fatal(err)
	}
	results := p.Results.Runs[0].Results
	if results[0].Properties == nil || string(results[0].Properties.SecuritySeverity) != "9.8" {
		t.Errorf("result 0 properties = %+v, want security-severity 9.8", results[0].Properties)
	}
	if results[1].Properties != nil || results[2].Properties != nil {
		t.Errorf("want no properties on results 1 and 2, got %+v and %+v", results[1].Properties, results[2].Properties)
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

func TestPredicateJSON_EmptyResults(t *testing.T) {
	p, err := compliance.FromSARIF([]byte(`{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"scanners":[{"name":"checkov","source":"sarif"}],"summary":{"passed":0,"failed":0,"skipped":0,"level":{"error":0,"warning":0,"note":0}},` +
		`"results":{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"checkov"}},"results":[]}]}}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
