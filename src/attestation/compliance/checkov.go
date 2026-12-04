package compliance

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// checkovLevel and checkovScore map a Checkov severity to a SARIF level and
// security-severity score, as Checkov's own SARIF output does.
var (
	checkovLevel = map[string]string{"critical": "error", "high": "error", "medium": "warning", "low": "note", "none": "none"}
	checkovScore = map[string]string{"critical": "10.0", "high": "8.9", "medium": "6.9", "low": "3.9", "none": "0.0"}
)

type checkovReport struct {
	CheckType string `json:"check_type"`
	Results   struct {
		Passed  []checkovRecord `json:"passed_checks"`
		Failed  []checkovRecord `json:"failed_checks"`
		Skipped []checkovRecord `json:"skipped_checks"`
	} `json:"results"`
	Summary struct {
		CheckovVersion string `json:"checkov_version"`
	} `json:"summary"`
	// CheckovVersion is set instead of Summary when nothing was scanned.
	CheckovVersion string `json:"checkov_version"`
}

type checkovRecord struct {
	CheckID          string  `json:"check_id"`
	CheckName        string  `json:"check_name"`
	ShortDescription *string `json:"short_description"`
	CheckResult      struct {
		Result string `json:"result"`
	} `json:"check_result"`
	RepoFilePath         string          `json:"repo_file_path"`
	FileLineRange        []int           `json:"file_line_range"`
	Resource             string          `json:"resource"`
	ResourceAddress      string          `json:"resource_address"`
	Guideline            string          `json:"guideline"`
	Severity             *string         `json:"severity"`
	VulnerabilityDetails json.RawMessage `json:"vulnerability_details"`
}

// FromCheckovJSON builds the predicate for `checkov -o json` output. It reads
// the same results Checkov's SARIF output holds, failed and skipped checks
// with the same levels, plus a result of kind "pass" for each passed check,
// which Checkov's SARIF output leaves out. Checkov run with --quiet writes
// only failed checks.
func FromCheckovJSON(data []byte) (Predicate, error) {
	reports, err := parseCheckov(data)
	if err != nil {
		return Predicate{}, err
	}

	run := Run{Tool: Tool{Driver: Driver{Name: "Checkov"}}, Results: []Result{}}
	rules := map[string]bool{}
	for _, report := range reports {
		if run.Tool.Driver.Version == "" {
			run.Tool.Driver.Version = report.Summary.CheckovVersion
			if run.Tool.Driver.Version == "" {
				run.Tool.Driver.Version = report.CheckovVersion
			}
		}
		for _, records := range [][]checkovRecord{report.Results.Failed, report.Results.Skipped, report.Results.Passed} {
			for _, record := range records {
				if record.CheckID == "" {
					continue
				}
				if !rules[record.CheckID] {
					rules[record.CheckID] = true
					run.Tool.Driver.Rules = append(run.Tool.Driver.Rules, Rule{ID: record.CheckID, HelpURI: record.Guideline, Properties: checkovSeverity(record)})
				}
				run.Results = append(run.Results, checkovResult(record))
			}
		}
	}

	sarif, err := json.Marshal(Log{Version: "2.1.0", Runs: []Run{run}})
	if err != nil {
		return Predicate{}, fmt.Errorf("encode SARIF: %w", err)
	}
	return fromSARIF(sarif, SourceCheckovJSON)
}

// parseCheckov reads one report, a list of reports (one per framework), or
// the summary Checkov writes when it found nothing to scan.
func parseCheckov(data []byte) ([]checkovReport, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var reports []checkovReport
		if err := json.Unmarshal(trimmed, &reports); err != nil {
			return nil, fmt.Errorf("parse Checkov JSON: %w", err)
		}
		return reports, nil
	}
	var report checkovReport
	if err := json.Unmarshal(trimmed, &report); err != nil {
		return nil, fmt.Errorf("parse Checkov JSON: %w", err)
	}
	return []checkovReport{report}, nil
}

func checkovResult(record checkovRecord) Result {
	r := Result{RuleID: record.CheckID, Kind: "fail", Message: Message{Text: record.CheckName}}
	if record.ShortDescription != nil && *record.ShortDescription != "" {
		r.Message.Text = *record.ShortDescription
	}
	switch record.CheckResult.Result {
	case "PASSED":
		r.Kind, r.Level = "pass", "none"
	case "SKIPPED":
		kind := "inSource"
		if len(record.VulnerabilityDetails) > 0 && string(record.VulnerabilityDetails) != "null" {
			kind = "external"
		}
		r.Suppressions = []Suppression{{Kind: kind}}
	}
	if r.Kind == "fail" {
		switch {
		case record.Severity != nil:
			r.Level = checkovLevel[strings.ToLower(*record.Severity)]
			if r.Level == "" {
				r.Level = "none"
			}
		case record.CheckResult.Result == "FAILED":
			r.Level = "error"
		default:
			r.Level = "warning"
		}
	}
	var loc Location
	if path := strings.TrimLeft(record.RepoFilePath, "/"); path != "" {
		region := &Region{StartLine: 1}
		if len(record.FileLineRange) > 0 && record.FileLineRange[0] > 0 {
			region.StartLine = record.FileLineRange[0]
			if len(record.FileLineRange) > 1 {
				region.EndLine = record.FileLineRange[1]
			}
		}
		loc.PhysicalLocation = &PhysicalLocation{ArtifactLocation: ArtifactLocation{URI: escapePath(path)}, Region: region}
	}
	if address := cmp.Or(record.ResourceAddress, record.Resource); address != "" {
		loc.LogicalLocations = []LogicalLocation{{FullyQualifiedName: address, Kind: "resource"}}
	}
	if loc.PhysicalLocation != nil || loc.LogicalLocations != nil {
		r.Locations = []Location{loc}
	}
	return r
}

func checkovSeverity(record checkovRecord) *Properties {
	if record.Severity == nil {
		return nil
	}
	score, ok := checkovScore[strings.ToLower(*record.Severity)]
	if !ok {
		score = "0.0"
	}
	return &Properties{SecuritySeverity: json.RawMessage(`"` + score + `"`)}
}

func escapePath(path string) string {
	segments := strings.Split(path, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return strings.Join(segments, "/")
}
