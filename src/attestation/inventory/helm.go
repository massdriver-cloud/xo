package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	yaml "gopkg.in/yaml.v3"
)

type k8sObject struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
}

// FromHelmManifest reads the objects in `helm get manifest` output, one
// component per object.
//
// An object's bom-ref is its group, kind, namespace and name, such as
// "apps/Deployment:production/my-app", since that is how it is found in the
// cluster. namespace is the release namespace, which Helm gives objects whose
// manifest sets none. A manifest doesn't say whether an object is
// cluster-scoped, so live is the same objects as the cluster holds them, for
// example `kubectl get -f <manifest> -o json` output, and an object live
// holds with no namespace keeps none. live may be nil.
//
// The hash covers the object as rendered, since the live object also holds
// fields the cluster sets and changes.
func FromHelmManifest(manifest, live []byte, namespace string) ([]Component, error) {
	clusterScoped, err := liveClusterScoped(live)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(manifest))
	components := []Component{}
	for {
		var node yaml.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			return components, nil
		}
		if err == nil {
			keepLastKeys(&node)
		}
		var doc map[string]any
		if err == nil {
			err = node.Decode(&doc)
		}
		if err != nil {
			return nil, fmt.Errorf("parse helm manifest: %w", err)
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return nil, fmt.Errorf("encode helm manifest object: %w", err)
		}
		var obj k8sObject
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, fmt.Errorf("parse helm manifest object: %w", err)
		}
		if obj.Kind == "" || obj.Metadata.Name == "" {
			continue
		}
		c, err := helmComponent(obj, raw, clusterScoped, namespace)
		if err != nil {
			return nil, err
		}
		components = append(components, c)
	}
}

// keepLastKeys drops all but the last of each repeated mapping key, as
// Kubernetes does when it reads a manifest.
func keepLastKeys(n *yaml.Node) {
	if n.Kind == yaml.MappingNode {
		last := map[string]int{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			last[n.Content[i].Value] = i
		}
		content := n.Content[:0]
		for i := 0; i+1 < len(n.Content); i += 2 {
			if last[n.Content[i].Value] == i {
				content = append(content, n.Content[i], n.Content[i+1])
			}
		}
		n.Content = content
	}
	for _, c := range n.Content {
		keepLastKeys(c)
	}
}

func helmComponent(obj k8sObject, raw []byte, clusterScoped map[string]bool, namespace string) (Component, error) {
	ns := obj.Metadata.Namespace
	if ns == "" && !clusterScoped[objectKey(obj.APIVersion, obj.Kind, obj.Metadata.Name)] {
		ns = namespace
	}

	address := k8sAddress(ns, obj.Metadata.Name)
	c := Component{
		Type:       TypePlatform,
		BOMRef:     k8sID(obj.APIVersion, obj.Kind, ns, obj.Metadata.Name),
		Name:       address,
		Properties: properties(PropType, groupKind(obj.APIVersion, obj.Kind), PropAddress, address),
	}
	if group(obj.APIVersion) == "" && (obj.Kind == "ConfigMap" || obj.Kind == "Secret") {
		c.Type = TypeData
	}
	var err error
	if c.Hashes, err = ConfigHash(json.RawMessage(raw)); err != nil {
		return Component{}, fmt.Errorf("object %s %s: %w", obj.Kind, address, err)
	}
	return c, nil
}

// liveClusterScoped returns the objects in live that have no namespace. live
// is one object or a List.
func liveClusterScoped(live []byte) (map[string]bool, error) {
	clusterScoped := map[string]bool{}
	if len(bytes.TrimSpace(live)) == 0 {
		return clusterScoped, nil
	}
	var list struct {
		k8sObject
		Items []k8sObject `json:"items"`
	}
	if err := json.Unmarshal(live, &list); err != nil {
		return nil, fmt.Errorf("parse live objects: %w", err)
	}
	objects := list.Items
	if !strings.HasSuffix(list.Kind, "List") {
		objects = []k8sObject{list.k8sObject}
	}
	for _, o := range objects {
		if o.Metadata.Namespace == "" && o.Metadata.Name != "" {
			clusterScoped[objectKey(o.APIVersion, o.Kind, o.Metadata.Name)] = true
		}
	}
	return clusterScoped, nil
}

// objectKey identifies an object by group, not version, since the cluster
// may return a different version of the same object than the chart wrote.
func objectKey(apiVersion, kind, name string) string {
	return group(apiVersion) + "/" + kind + "/" + name
}

// k8sID identifies an object by its type and address, joined by ":", which
// no group, kind, namespace or name holds.
func k8sID(apiVersion, kind, namespace, name string) string {
	return groupKind(apiVersion, kind) + ":" + k8sAddress(namespace, name)
}

func k8sAddress(namespace, name string) string {
	if namespace == "" {
		return name
	}
	return namespace + "/" + name
}

// groupKind names an object's type by its apiVersion without the version,
// "apps/Deployment", or "Service" for the core group. The version is the
// schema the chart was written against, and the same object is served in each.
func groupKind(apiVersion, kind string) string {
	if g := group(apiVersion); g != "" {
		return g + "/" + kind
	}
	return kind
}

func group(apiVersion string) string {
	g, _, found := strings.Cut(apiVersion, "/")
	if !found {
		return ""
	}
	return g
}
