// Package inventory builds the inventory predicate: the cloud resources one
// step of a deployment manages after it ran, read from the IaC tool's own
// record (state, release manifest, or deployment stack).
package inventory

import (
	"crypto/sha256"
	"encoding/hex"

	"xo/src/attestation"
)

// PredicateType is the Massdriver inventory predicate type.
const PredicateType = "https://massdriver.cloud/attestations/inventory/v1"

// Predicate is the inventory of one step.
type Predicate struct {
	// Tool is the IaC tool that manages the resources, for example "opentofu".
	Tool        string `json:"tool,omitempty"`
	ToolVersion string `json:"tool_version,omitempty"`
	// Source names the record the inventory was read from, such as the
	// state file, by digest only. Nil when the record was not supplied.
	Source *attestation.ResourceDescriptor `json:"source,omitempty"`
	// Resources is never nil, so an empty inventory encodes as [].
	Resources []Resource `json:"resources"`
}

// Resource is one cloud resource.
type Resource struct {
	// Type is the tool's resource type, for example "aws_s3_bucket".
	Type string `json:"type"`
	// Name is the resource's name in the tool, for example "logs".
	Name string `json:"name"`
	// ID is the cloud identifier, for example an ARN, when the tool has one.
	ID string `json:"id,omitempty"`
	// Key tells apart resources with the same type and name: a for_each key
	// (string) or count index (int).
	Key any `json:"key,omitempty"`
}

// Source describes a record by its sha256 digest, without its content.
func Source(name, mediaType string, content []byte) *attestation.ResourceDescriptor {
	sum := sha256.Sum256(content)
	return &attestation.ResourceDescriptor{
		Name:      name,
		MediaType: mediaType,
		Digest:    map[string]string{"sha256": hex.EncodeToString(sum[:])},
	}
}
