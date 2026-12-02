// Package compliance builds the compliance predicate: a scanner's SARIF
// report of one step's plan, carried as the scanner wrote it, with a summary.
package compliance

import (
	"encoding/json"
	"errors"
	"fmt"
)

// PredicateType is the Massdriver compliance predicate type.
const PredicateType = "https://massdriver.cloud/attestations/compliance/v1"

// Predicate is the result of the scans in one SARIF report.
type Predicate struct {
	Scanners []Scanner `json:"scanners"`
	Summary  Summary   `json:"summary"`
	// Results is the SARIF 2.1.0 report, unchanged.
	Results json.RawMessage `json:"results"`
}

// Scanner is the tool of one SARIF run.
type Scanner struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Summary counts the report's results.
type Summary struct {
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	// Level counts the failed results by SARIF level.
	Level Level `json:"level"`
}

// Level counts results by SARIF level.
type Level struct {
	Error   int `json:"error"`
	Warning int `json:"warning"`
	Note    int `json:"note"`
}

type sarifLog struct {
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool struct {
		Driver struct {
			Name            string `json:"name"`
			Version         string `json:"version"`
			SemanticVersion string `json:"semanticVersion"`
		} `json:"driver"`
	} `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifResult struct {
	Kind         string `json:"kind"`
	Level        string `json:"level"`
	Suppressions []struct {
		Status string `json:"status"`
	} `json:"suppressions"`
}

// FromSARIF builds the predicate for a SARIF 2.1.0 report.
//
// A result of kind "pass" passed. A suppressed result, or one of kind
// "notApplicable", "informational", "open", or "review", was skipped. Any
// other result failed and is counted by its level, which defaults to
// "warning" as in SARIF.
func FromSARIF(report []byte) (Predicate, error) {
	var log sarifLog
	if err := json.Unmarshal(report, &log); err != nil {
		return Predicate{}, fmt.Errorf("parse SARIF: %w", err)
	}
	if log.Version != "2.1.0" {
		return Predicate{}, fmt.Errorf("unsupported SARIF version %q: want 2.1.0", log.Version)
	}
	if len(log.Runs) == 0 {
		return Predicate{}, errors.New("SARIF report has no runs")
	}

	p := Predicate{Scanners: []Scanner{}, Results: json.RawMessage(report)}
	for _, run := range log.Runs {
		d := run.Tool.Driver
		version := d.SemanticVersion
		if version == "" {
			version = d.Version
		}
		p.Scanners = append(p.Scanners, Scanner{Name: d.Name, Version: version})
		for _, r := range run.Results {
			count(&p.Summary, r)
		}
	}
	return p, nil
}

func count(s *Summary, r sarifResult) {
	switch {
	case suppressed(r):
		s.Skipped++
		return
	case r.Kind == "pass":
		s.Passed++
		return
	case r.Kind == "notApplicable", r.Kind == "informational", r.Kind == "open", r.Kind == "review":
		s.Skipped++
		return
	}
	s.Failed++
	switch r.Level {
	case "error":
		s.Level.Error++
	case "note":
		s.Level.Note++
	case "warning", "":
		s.Level.Warning++
	}
}

// suppressed is true when a suppression applies. A suppression whose status
// is "rejected" does not apply.
func suppressed(r sarifResult) bool {
	for _, s := range r.Suppressions {
		if s.Status != "rejected" {
			return true
		}
	}
	return false
}
