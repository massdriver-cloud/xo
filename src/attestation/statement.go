// Package attestation builds in-toto attestations about a deployment and its
// steps, and pushes them to Massdriver.
package attestation

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// StatementType is the in-toto Statement v1 type.
const StatementType = "https://in-toto.io/Statement/v1"

// Statement is an in-toto Statement v1.
type Statement struct {
	Type          string               `json:"_type"`
	Subject       []ResourceDescriptor `json:"subject"`
	PredicateType string               `json:"predicateType"`
	Predicate     any                  `json:"predicate"`
}

// ResourceDescriptor is an in-toto ResourceDescriptor v1. At least one of
// URI, Digest, or Content is set.
type ResourceDescriptor struct {
	Name        string            `json:"name,omitempty"`
	URI         string            `json:"uri,omitempty"`
	Digest      map[string]string `json:"digest,omitempty"`
	MediaType   string            `json:"mediaType,omitempty"`
	Annotations map[string]any    `json:"annotations,omitempty"`
}

// Digest parses an OCI digest such as "sha256:ab12…" into the in-toto
// digest set {"sha256": "ab12…"}.
func Digest(oci string) (map[string]string, error) {
	algorithm, hex, ok := strings.Cut(oci, ":")
	if !ok || algorithm == "" || hex == "" {
		return nil, fmt.Errorf("invalid digest %q", oci)
	}
	return map[string]string{algorithm: hex}, nil
}

// NewStatement builds a statement about one subject.
func NewStatement(subject ResourceDescriptor, predicateType string, predicate any) (*Statement, error) {
	if len(subject.Digest) == 0 {
		return nil, errors.New("statement subject must have a digest")
	}
	if predicateType == "" {
		return nil, errors.New("predicate type is required")
	}
	return &Statement{
		Type:          StatementType,
		Subject:       []ResourceDescriptor{subject},
		PredicateType: predicateType,
		Predicate:     predicate,
	}, nil
}

// Marshal encodes the statement as JSON.
func (s *Statement) Marshal() ([]byte, error) {
	return json.Marshal(s)
}
