package inventory

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FromAzureStack reads the managed resources in `az stack ... show -o json`
// output. The type is the Azure resource type, for example
// "Microsoft.Sql/servers/databases", the name is the resource name, for
// example "server/db", and the ID is the full resource ID.
func FromAzureStack(data []byte) ([]Resource, error) {
	var stack struct {
		Resources  []stackResource `json:"resources"`
		Properties struct {
			Resources []stackResource `json:"resources"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(data, &stack); err != nil {
		return nil, fmt.Errorf("parse az stack output: %w", err)
	}
	entries := stack.Resources
	if len(entries) == 0 {
		entries = stack.Properties.Resources
	}
	resources := []Resource{}
	for _, e := range entries {
		if e.ID == "" || (e.Status != "" && !strings.EqualFold(e.Status, "managed")) {
			continue
		}
		resourceType, name := azureTypeAndName(e.ID)
		resources = append(resources, Resource{Type: resourceType, Name: name, ID: e.ID})
	}
	return resources, nil
}

type stackResource struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// azureTypeAndName splits a resource ID's provider path, for example
// ".../providers/Microsoft.Sql/servers/srv/databases/db", into the type
// "Microsoft.Sql/servers/databases" and the name "srv/db".
func azureTypeAndName(id string) (string, string) {
	const marker = "/providers/"
	i := strings.LastIndex(strings.ToLower(id), marker)
	if i < 0 {
		parts := strings.Split(strings.TrimRight(id, "/"), "/")
		return "unknown", parts[len(parts)-1]
	}
	segments := strings.Split(strings.Trim(id[i+len(marker):], "/"), "/")
	types := []string{segments[0]}
	var names []string
	for j := 1; j+1 < len(segments); j += 2 {
		types = append(types, segments[j])
		names = append(names, segments[j+1])
	}
	return strings.Join(types, "/"), strings.Join(names, "/")
}
