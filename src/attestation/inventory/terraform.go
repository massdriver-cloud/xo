package inventory

import (
	"encoding/json"
	"fmt"
	"strconv"
)

type tfShow struct {
	Values *struct {
		RootModule *tfModule `json:"root_module"`
	} `json:"values"`
}

type tfModule struct {
	Resources    []tfResource `json:"resources"`
	ChildModules []tfModule   `json:"child_modules"`
}

type tfResource struct {
	Address      string          `json:"address"`
	Mode         string          `json:"mode"`
	Type         string          `json:"type"`
	Name         string          `json:"name"`
	Index        json.RawMessage `json:"index"`
	ProviderName string          `json:"provider_name"`
	Values       json.RawMessage `json:"values"`
}

// FromTerraformShow reads the managed resources in `terraform show -json` or
// `tofu show -json` output, one component per resource instance.
//
// The bom-ref is the resource's `arn` when it has one, and its `id`
// otherwise. The name is the resource's address within its module, for
// example `aws_iam_role.task["worker"]`, and the full address is a property.
// The hash covers all of the resource's values, sensitive ones included.
func FromTerraformShow(data []byte) ([]Component, error) {
	var show tfShow
	if err := json.Unmarshal(data, &show); err != nil {
		return nil, fmt.Errorf("parse terraform show output: %w", err)
	}
	components := []Component{}
	if show.Values == nil || show.Values.RootModule == nil {
		return components, nil
	}
	return collectModule(*show.Values.RootModule, components)
}

func collectModule(module tfModule, components []Component) ([]Component, error) {
	for _, r := range module.Resources {
		if r.Mode != "managed" {
			continue
		}
		c, err := tfComponent(r)
		if err != nil {
			return nil, fmt.Errorf("resource %s: %w", r.Address, err)
		}
		components = append(components, c)
	}
	for _, child := range module.ChildModules {
		var err error
		if components, err = collectModule(child, components); err != nil {
			return nil, err
		}
	}
	return components, nil
}

func tfComponent(r tfResource) (Component, error) {
	index, err := tfIndex(r.Index)
	if err != nil {
		return Component{}, err
	}
	c := Component{
		Type:       TypePlatform,
		Name:       r.Type + "." + r.Name + index,
		Properties: properties(PropType, r.Type, PropAddress, r.Address, PropProvider, r.ProviderName),
	}
	if len(r.Values) == 0 || string(r.Values) == "null" {
		return c, nil
	}
	var ids struct {
		ARN any `json:"arn"`
		ID  any `json:"id"`
	}
	if err := json.Unmarshal(r.Values, &ids); err != nil {
		return Component{}, fmt.Errorf("parse values: %w", err)
	}
	if arn, ok := ids.ARN.(string); ok && arn != "" {
		c.BOMRef = arn
	} else if id, ok := ids.ID.(string); ok {
		c.BOMRef = id
	}
	if c.Hashes, err = ConfigHash(r.Values); err != nil {
		return Component{}, err
	}
	return c, nil
}

// tfIndex formats a count index or for_each key as it appears in an
// address: [0] or ["worker"].
func tfIndex(index json.RawMessage) (string, error) {
	if len(index) == 0 || string(index) == "null" {
		return "", nil
	}
	var key any
	if err := json.Unmarshal(index, &key); err != nil {
		return "", fmt.Errorf("parse index: %w", err)
	}
	switch k := key.(type) {
	case string:
		return "[" + strconv.Quote(k) + "]", nil
	case float64:
		return "[" + string(index) + "]", nil
	default:
		return "", fmt.Errorf("unsupported index %s", index)
	}
}
