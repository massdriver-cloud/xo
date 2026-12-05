// Package inventory builds the inventory predicate: a CycloneDX 1.6 bill of
// materials of the resources one step of a deployment manages, read from the
// IaC tool's own output.
package inventory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gowebpki/jcs"
)

// PredicateType is the in-toto predicate type of a CycloneDX BOM.
const PredicateType = "https://cyclonedx.org/bom"

// Component types for resources.
const (
	TypePlatform = "platform"
	TypeData     = "data"
)

// Property names for what CycloneDX has no field for.
const (
	PropType     = "massdriver:iac:type"
	PropAddress  = "massdriver:iac:address"
	PropProvider = "massdriver:iac:provider"
	// PropID holds a resource's cloud ID when a resource before it in the
	// same BOM has the same one, since a bom-ref must be unique.
	PropID = "massdriver:iac:id"
)

// BOM is a CycloneDX 1.6 bill of materials.
type BOM struct {
	BOMFormat   string   `json:"bomFormat"`
	SpecVersion string   `json:"specVersion"`
	Metadata    Metadata `json:"metadata"`
	// Components is never nil, so an empty inventory encodes as [].
	Components []Component `json:"components"`
}

// Metadata records when the inventory was read and with which tool.
type Metadata struct {
	Timestamp string `json:"timestamp,omitempty"`
	Tools     Tools  `json:"tools"`
}

// Tools lists the tools that produced the BOM.
type Tools struct {
	Components []Component `json:"components"`
}

// Component is one resource, or one tool in [Tools].
type Component struct {
	Type string `json:"type"`
	// BOMRef is the resource's cloud ID: the ID the platform that holds it
	// finds it by.
	BOMRef     string     `json:"bom-ref,omitempty"`
	Name       string     `json:"name"`
	Version    string     `json:"version,omitempty"`
	Hashes     []Hash     `json:"hashes,omitempty"`
	Properties []Property `json:"properties,omitempty"`
}

// Hash is a digest of a resource's configuration.
type Hash struct {
	Alg     string `json:"alg"`
	Content string `json:"content"`
}

// Property is a name and value CycloneDX has no field for.
type Property struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// New returns the BOM of components, read at t with tool at version. A
// bom-ref that an earlier component has is moved to [PropID], as when a
// resource that only configures another reports the other's ID.
func New(tool, version string, t time.Time, components []Component) BOM {
	if components == nil {
		components = []Component{}
	}
	seen := map[string]bool{}
	for i, c := range components {
		if c.BOMRef == "" {
			continue
		}
		if seen[c.BOMRef] {
			components[i].Properties = append(components[i].Properties, Property{Name: PropID, Value: c.BOMRef})
			components[i].BOMRef = ""
		}
		seen[c.BOMRef] = true
	}
	return BOM{
		BOMFormat:   "CycloneDX",
		SpecVersion: "1.6",
		Metadata: Metadata{
			Timestamp: t.UTC().Format(time.RFC3339),
			Tools:     Tools{Components: []Component{{Type: "application", Name: tool, Version: version}}},
		},
		Components: components,
	}
}

// ConfigHash returns the SHA-256 of a configuration's RFC 8785 canonical
// JSON, so the same configuration always has the same hash.
func ConfigHash(config any) ([]Hash, error) {
	raw, ok := config.(json.RawMessage)
	if !ok {
		var err error
		if raw, err = json.Marshal(config); err != nil {
			return nil, fmt.Errorf("encode configuration: %w", err)
		}
	}
	canonical, err := jcs.Transform(raw)
	if err != nil {
		return nil, fmt.Errorf("canonicalize configuration: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return []Hash{{Alg: "SHA-256", Content: hex.EncodeToString(sum[:])}}, nil
}

func properties(pairs ...string) []Property {
	var props []Property
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			props = append(props, Property{Name: pairs[i], Value: pairs[i+1]})
		}
	}
	return props
}
