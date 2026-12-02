package inventory

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type tfShow struct {
	Values *struct {
		RootModule *tfModule `json:"root_module"`
	} `json:"values"`
}

type tfModule struct {
	Address      string       `json:"address"`
	Resources    []tfResource `json:"resources"`
	ChildModules []tfModule   `json:"child_modules"`
}

type tfResource struct {
	Mode   string         `json:"mode"`
	Type   string         `json:"type"`
	Name   string         `json:"name"`
	Index  any            `json:"index"`
	Values map[string]any `json:"values"`
}

// FromTerraformShow reads the managed resources in `terraform show -json` or
// `tofu show -json` output. A resource in a module is named with its module
// address, for example "module.network.db", so names stay unique. The ID is
// the resource's `arn` when it has one, and its `id` otherwise.
func FromTerraformShow(data []byte) ([]Resource, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var show tfShow
	if err := dec.Decode(&show); err != nil {
		return nil, fmt.Errorf("parse terraform show output: %w", err)
	}
	resources := []Resource{}
	if show.Values == nil || show.Values.RootModule == nil {
		return resources, nil
	}
	return collectModule(*show.Values.RootModule, resources)
}

func collectModule(module tfModule, resources []Resource) ([]Resource, error) {
	for _, r := range module.Resources {
		if r.Mode != "managed" {
			continue
		}
		name := r.Name
		if module.Address != "" {
			name = module.Address + "." + r.Name
		}
		key, err := tfKey(r.Index)
		if err != nil {
			return nil, fmt.Errorf("resource %s.%s: %w", r.Type, name, err)
		}
		resources = append(resources, Resource{Type: r.Type, Name: name, ID: tfID(r.Values), Key: key})
	}
	for _, child := range module.ChildModules {
		var err error
		if resources, err = collectModule(child, resources); err != nil {
			return nil, err
		}
	}
	return resources, nil
}

func tfID(values map[string]any) string {
	if arn, ok := values["arn"].(string); ok && arn != "" {
		return arn
	}
	id, _ := values["id"].(string)
	return id
}

func tfKey(index any) (any, error) {
	switch v := index.(type) {
	case nil:
		return nil, nil
	case string:
		return v, nil
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return nil, fmt.Errorf("invalid count index %s", v)
		}
		return int(n), nil
	default:
		return nil, fmt.Errorf("unsupported index %v", v)
	}
}
