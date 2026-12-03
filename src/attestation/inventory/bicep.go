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
// property.
//
// The stack output holds no resource configuration. snapshot is the output of
// `bicep snapshot` for the template and parameters the stack was deployed
// with, and may be nil. A resource's hash covers its entry in the snapshot:
// its configuration with parameters and expressions evaluated, except values
// only Azure knows at deploy time, such as reference(). A resource with no
// entry in the snapshot has no hash.
func FromAzureStack(data, snapshot []byte) ([]Component, error) {
	var stack struct {
		Resources  []stackResource `json:"resources"`
		Properties struct {
			Resources []stackResource `json:"resources"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(data, &stack); err != nil {
		return nil, fmt.Errorf("parse az stack output: %w", err)
	}
	configs, err := snapshotConfigs(snapshot)
	if err != nil {
		return nil, err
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
		c := Component{
			Type:       TypePlatform,
			BOMRef:     e.ID,
			Name:       name,
			Properties: properties(PropType, resourceType),
		}
		if config, ok := configs[strings.ToLower(e.ID)]; ok {
			if c.Hashes, err = ConfigHash(config); err != nil {
				return nil, fmt.Errorf("resource %s: %w", e.ID, err)
			}
		}
		components = append(components, c)
	}
	return components, nil
}

// snapshotConfigs maps each predicted resource in a `bicep snapshot` file to
// its configuration, keyed by its resource ID in lower case, since Azure
// resource IDs are not case-sensitive.
func snapshotConfigs(snapshot []byte) (map[string]json.RawMessage, error) {
	configs := map[string]json.RawMessage{}
	if len(snapshot) == 0 {
		return configs, nil
	}
	var parsed struct {
		PredictedResources []json.RawMessage `json:"predictedResources"`
	}
	if err := json.Unmarshal(snapshot, &parsed); err != nil {
		return nil, fmt.Errorf("parse bicep snapshot: %w", err)
	}
	for _, resource := range parsed.PredictedResources {
		var r struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(resource, &r); err != nil {
			return nil, fmt.Errorf("parse bicep snapshot resource: %w", err)
		}
		if r.ID != "" {
			configs[strings.ToLower(r.ID)] = resource
		}
	}
	return configs, nil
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
