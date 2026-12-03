package inventory

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FromAzureStack reads the managed resources in `az stack <scope> create` or
// `az stack <scope> show` output, one component per resource. The bom-ref is
// the Azure resource ID, the name is the resource name, for example
// "srv/db", and the type, for example "Microsoft.Sql/servers/databases", is a
// property. The output holds no resource configuration, so there is no hash.
func FromAzureStack(data []byte) ([]Component, error) {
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
	components := []Component{}
	for _, e := range entries {
		if e.ID == "" || (e.Status != "" && !strings.EqualFold(e.Status, "managed")) {
			continue
		}
		resourceType, name := azureTypeAndName(e.ID)
		components = append(components, Component{
			Type:       TypePlatform,
			BOMRef:     e.ID,
			Name:       name,
			Properties: properties(PropType, resourceType),
		})
	}
	return components, nil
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
