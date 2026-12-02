package inventory

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	yaml "gopkg.in/yaml.v3"
)

// FromHelmManifest reads the objects in `helm get manifest` output. The type
// is the object's group and kind, as Kubernetes writes it: "Deployment.apps",
// or "Service" for the core group. The ID is "<namespace>/<name>", using
// namespace for objects whose manifest does not set one; cluster-scoped
// objects get just the name.
func FromHelmManifest(data []byte, namespace string) ([]Resource, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	resources := []Resource{}
	for {
		var object struct {
			APIVersion string `yaml:"apiVersion"`
			Kind       string `yaml:"kind"`
			Metadata   struct {
				Name      string `yaml:"name"`
				Namespace string `yaml:"namespace"`
			} `yaml:"metadata"`
		}
		err := dec.Decode(&object)
		if errors.Is(err, io.EOF) {
			return resources, nil
		}
		if err != nil {
			return nil, fmt.Errorf("parse helm manifest: %w", err)
		}
		if object.Kind == "" || object.Metadata.Name == "" {
			continue
		}
		ns := object.Metadata.Namespace
		if ns == "" {
			ns = namespace
		}
		id := object.Metadata.Name
		if ns != "" {
			id = ns + "/" + id
		}
		resources = append(resources, Resource{
			Type: groupKind(object.APIVersion, object.Kind),
			Name: object.Metadata.Name,
			ID:   id,
		})
	}
}

func groupKind(apiVersion, kind string) string {
	group, _, found := strings.Cut(apiVersion, "/")
	if !found || group == "" {
		return kind
	}
	return kind + "." + group
}
