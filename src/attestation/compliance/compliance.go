// Package compliance builds the compliance predicate: a scanner's SARIF
// report of one step, pruned to the fields Massdriver shows, with a summary.
package compliance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
)

// PredicateType is the Massdriver compliance predicate type.
const PredicateType = "https://massdriver.cloud/attestations/compliance/v1"

// Predicate is the result of the scans in one SARIF report.
type Predicate struct {
	Scanners []Scanner `json:"scanners"`
	Summary  Summary   `json:"summary"`
	// Results is the SARIF 2.1.0 report, pruned by [Prune].
	Results Log `json:"results"`
}

// Scanner is the tool of one SARIF run.
type Scanner struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	// Source is the scanner output the run was read from: [SourceSARIF], or
	// a native format xo converted to SARIF, such as [SourceCheckovJSON].
	Source string `json:"source"`
}

// Scanner output formats.
const (
	SourceSARIF       = "sarif"
	SourceCheckovJSON = "checkov-json"
)

// Summary counts the report's results by [Outcome].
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

// Outcome is how a result counts in the [Summary].
type Outcome string

// Outcomes of a result.
const (
	Failed  Outcome = "failed"
	Passed  Outcome = "passed"
	Skipped Outcome = "skipped"
)

// FromSARIF builds the predicate for a SARIF 2.1.0 report from any scanner:
// it counts the full report, then prunes it.
func FromSARIF(report []byte) (Predicate, error) {
	return fromSARIF(report, SourceSARIF)
}

func fromSARIF(report []byte, source string) (Predicate, error) {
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

	p := Predicate{Scanners: []Scanner{}, Results: Log{Version: log.Version, Runs: []Run{}}}
	for _, run := range log.Runs {
		pruned := pruneRun(run)
		p.Scanners = append(p.Scanners, Scanner{Name: pruned.Tool.Driver.Name, Version: pruned.Tool.Driver.Version, Source: source})
		for _, r := range pruned.Results {
			p.Summary.add(r)
		}
		p.Results.Runs = append(p.Results.Runs, pruned)
	}
	return p, nil
}

// Classify returns a result's outcome under SARIF 2.1.0. A result with a
// suppression in effect (§3.35) was skipped. Otherwise a result of kind
// "pass" passed, a result of kind "notApplicable", "informational", "open"
// or "review" was skipped, and any other result failed (§3.27.9).
func Classify(r Result) Outcome {
	if Suppressed(r.Suppressions) {
		return Skipped
	}
	switch r.Kind {
	case "", "fail":
		return Failed
	case "pass":
		return Passed
	default:
		return Skipped
	}
}

// Suppressed is true when a suppression is in effect: one whose status is
// "accepted", or absent. SARIF defines no default status, and scanners such
// as Checkov write suppressions without one.
func Suppressed(suppressions []Suppression) bool {
	for _, s := range suppressions {
		if s.Status == "" || s.Status == "accepted" {
			return true
		}
	}
	return false
}

func (s *Summary) add(r Result) {
	switch Classify(r) {
	case Passed:
		s.Passed++
	case Skipped:
		s.Skipped++
	case Failed:
		s.Failed++
		switch r.Level {
		case "error":
			s.Level.Error++
		case "warning":
			s.Level.Warning++
		case "note":
			s.Level.Note++
		}
	}
}

func pruneRun(run sarifRun) Run {
	d := run.Tool.Driver
	version := d.SemanticVersion
	if version == "" {
		version = d.Version
	}
	out := Run{Tool: Tool{Driver: Driver{Name: d.Name, Version: version}}, Results: []Result{}}
	for _, rule := range d.Rules {
		if rule.ID != "" {
			out.Tool.Driver.Rules = append(out.Tool.Driver.Rules, Rule{ID: rule.ID, HelpURI: webURL(rule.HelpURI), Properties: severityOf(rule.Properties)})
		}
	}
	for _, r := range run.Results {
		out.Results = append(out.Results, pruneResult(run, r))
	}
	return out
}

func pruneResult(run sarifRun, r sarifResult) Result {
	rule := run.rule(r)
	out := Result{
		RuleID:     r.RuleID,
		Kind:       r.Kind,
		Message:    Message{Text: r.Message.Text},
		Properties: severityOf(r.Properties),
	}
	if out.RuleID == "" && rule != nil {
		out.RuleID = rule.ID
	}
	if out.Kind == "" {
		out.Kind = "fail"
	}
	out.Level = run.level(r, out.Kind, rule)
	for _, loc := range r.Locations {
		var l Location
		if pl := loc.PhysicalLocation; pl != nil && pl.ArtifactLocation != nil && pl.ArtifactLocation.URI != "" {
			l.PhysicalLocation = &PhysicalLocation{ArtifactLocation: ArtifactLocation{URI: pl.ArtifactLocation.URI}}
			if pl.Region != nil && pl.Region.StartLine > 0 {
				l.PhysicalLocation.Region = &Region{StartLine: pl.Region.StartLine}
				if pl.Region.EndLine >= pl.Region.StartLine {
					l.PhysicalLocation.Region.EndLine = pl.Region.EndLine
				}
			}
		}
		for _, ll := range loc.LogicalLocations {
			if ll.Name == "" && ll.FullyQualifiedName == "" && ll.Index != nil && *ll.Index >= 0 && *ll.Index < len(run.LogicalLocations) {
				ll = run.LogicalLocations[*ll.Index]
			}
			if ll.Name != "" || ll.FullyQualifiedName != "" {
				l.LogicalLocations = append(l.LogicalLocations, LogicalLocation{Name: ll.Name, FullyQualifiedName: ll.FullyQualifiedName, Kind: ll.Kind})
			}
		}
		if l.PhysicalLocation != nil || len(l.LogicalLocations) > 0 {
			out.Locations = append(out.Locations, l)
		}
	}
	for _, s := range r.Suppressions {
		out.Suppressions = append(out.Suppressions, Suppression{Kind: s.Kind, Status: s.Status})
	}
	return out
}

// rule returns the rule a result names by index or ID, or nil.
func (run sarifRun) rule(r sarifResult) *sarifRule {
	rules := run.Tool.Driver.Rules
	index, id := r.RuleIndex, r.RuleID
	if r.Rule != nil {
		if r.Rule.Index != nil {
			index = r.Rule.Index
		}
		if r.Rule.ID != "" {
			id = r.Rule.ID
		}
	}
	if index != nil && *index >= 0 && *index < len(rules) {
		return &rules[*index]
	}
	for i := range rules {
		if id != "" && rules[i].ID == id {
			return &rules[i]
		}
	}
	return nil
}

// level returns a result's effective level (§3.27.10): "none" unless it
// failed; otherwise its own level, the level its invocation's configuration
// override sets for its rule, its rule's default level, or "warning".
func (run sarifRun) level(r sarifResult, kind string, rule *sarifRule) string {
	if kind != "fail" {
		return "none"
	}
	if r.Level != "" {
		return r.Level
	}
	if rule == nil {
		return "warning"
	}
	if r.Provenance != nil && r.Provenance.InvocationIndex != nil {
		if i := *r.Provenance.InvocationIndex; i >= 0 && i < len(run.Invocations) {
			for _, o := range run.Invocations[i].RuleConfigurationOverrides {
				if o.Descriptor.names(run, rule) && o.Configuration.Level != "" {
					return o.Configuration.Level
				}
			}
		}
	}
	if rule.DefaultConfiguration != nil && rule.DefaultConfiguration.Level != "" {
		return rule.DefaultConfiguration.Level
	}
	return "warning"
}

func (ref descriptorRef) names(run sarifRun, rule *sarifRule) bool {
	if ref.Index != nil {
		rules := run.Tool.Driver.Rules
		return *ref.Index >= 0 && *ref.Index < len(rules) && &rules[*ref.Index] == rule
	}
	return ref.ID != "" && ref.ID == rule.ID
}

// severityOf keeps a "security-severity" property that is a string or a
// number, and drops every other property.
func severityOf(props map[string]json.RawMessage) *Properties {
	v := bytes.TrimSpace(props["security-severity"])
	if len(v) == 0 {
		return nil
	}
	var scalar any
	if err := json.Unmarshal(v, &scalar); err != nil {
		return nil
	}
	switch scalar.(type) {
	case string, float64:
		return &Properties{SecuritySeverity: json.RawMessage(v)}
	}
	return nil
}

// webURL returns uri when it is an http or https URL, and "" otherwise, so
// that a link shown to a person can't run script.
func webURL(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return uri
}
