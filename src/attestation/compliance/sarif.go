package compliance

import "encoding/json"

// Log is a SARIF 2.1.0 log holding only the fields Massdriver shows. Every
// other field of the scanner's report is left out, since fields such as
// region.snippet can hold values from the plan, secrets included.
type Log struct {
	Version string `json:"version"`
	Runs    []Run  `json:"runs"`
}

// Run is one scanner's run.
type Run struct {
	Tool    Tool     `json:"tool"`
	Results []Result `json:"results"`
}

// Tool is the scanner.
type Tool struct {
	Driver Driver `json:"driver"`
}

// Driver names the scanner and its rules.
type Driver struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Rules   []Rule `json:"rules,omitempty"`
}

// Rule is a scanner rule and the page that explains it.
type Rule struct {
	ID         string      `json:"id"`
	HelpURI    string      `json:"helpUri,omitempty"`
	Properties *Properties `json:"properties,omitempty"`
}

// Result is one finding. Kind and Level are always set: Level is the
// effective level, since the rule configuration it may come from is not kept.
type Result struct {
	RuleID       string        `json:"ruleId,omitempty"`
	Kind         string        `json:"kind"`
	Level        string        `json:"level"`
	Message      Message       `json:"message"`
	Locations    []Location    `json:"locations,omitempty"`
	Suppressions []Suppression `json:"suppressions,omitempty"`
	Properties   *Properties   `json:"properties,omitempty"`
}

// Message is a result's message text.
type Message struct {
	Text string `json:"text"`
}

// Location is where a result is: a file and lines, the resource it is
// about, or both.
type Location struct {
	PhysicalLocation *PhysicalLocation `json:"physicalLocation,omitempty"`
	LogicalLocations []LogicalLocation `json:"logicalLocations,omitempty"`
}

// LogicalLocation is a named thing a result is about, such as a resource
// address.
type LogicalLocation struct {
	Name               string `json:"name,omitempty"`
	FullyQualifiedName string `json:"fullyQualifiedName,omitempty"`
	Kind               string `json:"kind,omitempty"`
}

// PhysicalLocation is a file and, optionally, a line in it.
type PhysicalLocation struct {
	ArtifactLocation ArtifactLocation `json:"artifactLocation"`
	Region           *Region          `json:"region,omitempty"`
}

// ArtifactLocation is a file's URI.
type ArtifactLocation struct {
	URI string `json:"uri"`
}

// Region is the lines a result spans.
type Region struct {
	StartLine int `json:"startLine"`
	EndLine   int `json:"endLine,omitempty"`
}

// Suppression is a request to suppress a result, without its justification.
type Suppression struct {
	Kind   string `json:"kind,omitempty"`
	Status string `json:"status,omitempty"`
}

// Properties holds a rule's or result's security severity, a string or a
// number as the scanner wrote it.
type Properties struct {
	SecuritySeverity json.RawMessage `json:"security-severity,omitempty"`
}

// The fields of a scanner's report that are read.

type sarifLog struct {
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool struct {
		Driver struct {
			Name            string      `json:"name"`
			Version         string      `json:"version"`
			SemanticVersion string      `json:"semanticVersion"`
			Rules           []sarifRule `json:"rules"`
		} `json:"driver"`
	} `json:"tool"`
	Invocations []struct {
		RuleConfigurationOverrides []struct {
			Descriptor    descriptorRef `json:"descriptor"`
			Configuration struct {
				Level string `json:"level"`
			} `json:"configuration"`
		} `json:"ruleConfigurationOverrides"`
	} `json:"invocations"`
	LogicalLocations []sarifLogicalLocation `json:"logicalLocations"`
	Results          []sarifResult          `json:"results"`
}

type sarifRule struct {
	ID                   string `json:"id"`
	HelpURI              string `json:"helpUri"`
	DefaultConfiguration *struct {
		Level string `json:"level"`
	} `json:"defaultConfiguration"`
	Properties map[string]json.RawMessage `json:"properties"`
}

type descriptorRef struct {
	ID    string `json:"id"`
	Index *int   `json:"index"`
}

type sarifResult struct {
	RuleID    string         `json:"ruleId"`
	RuleIndex *int           `json:"ruleIndex"`
	Rule      *descriptorRef `json:"rule"`
	Kind      string         `json:"kind"`
	Level     string         `json:"level"`
	Message   struct {
		Text string `json:"text"`
	} `json:"message"`
	Locations []struct {
		PhysicalLocation *struct {
			ArtifactLocation *struct {
				URI string `json:"uri"`
			} `json:"artifactLocation"`
			Region *struct {
				StartLine int `json:"startLine"`
				EndLine   int `json:"endLine"`
			} `json:"region"`
		} `json:"physicalLocation"`
		LogicalLocations []sarifLogicalLocation `json:"logicalLocations"`
	} `json:"locations"`
	Suppressions []struct {
		Kind   string `json:"kind"`
		Status string `json:"status"`
	} `json:"suppressions"`
	Provenance *struct {
		InvocationIndex *int `json:"invocationIndex"`
	} `json:"provenance"`
	Properties map[string]json.RawMessage `json:"properties"`
}

type sarifLogicalLocation struct {
	Index              *int   `json:"index"`
	Name               string `json:"name"`
	FullyQualifiedName string `json:"fullyQualifiedName"`
	Kind               string `json:"kind"`
}
