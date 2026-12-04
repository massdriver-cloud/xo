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
		UID       string `json:"uid"`
	} `json:"metadata"`
}

// FromHelmManifest reads the objects in `helm get manifest` output, one
// component per object.
//
// live is the same objects as the cluster holds them, for example
// `kubectl get -f <manifest> -o json` output, and may be nil. An object's
// bom-ref is its uid in the cluster, as "k8s:uid:<uid>", and is left out
// when live has no such object. namespace is the release namespace, used for
// objects whose manifest sets none unless live shows they are cluster-scoped.
//
// The hash covers the object as rendered, Secrets included, since the live
// object also holds fields the cluster sets and changes.
func FromHelmManifest(manifest, live []byte, namespace string) ([]Component, error) {
	uids, err := liveUIDs(live)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(manifest))
	components := []Component{}
	for {
		var doc map[string]any
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return components, nil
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
		c, err := helmComponent(obj, raw, uids, namespace)
		if err != nil {
			return nil, err
		}
		components = append(components, c)
	}
}

func helmComponent(obj k8sObject, raw []byte, uids map[string]string, namespace string) (Component, error) {
	ns, uid := obj.Metadata.Namespace, ""
	if ns != "" {
		uid = uids[objectKey(obj.APIVersion, obj.Kind, ns, obj.Metadata.Name)]
	} else if u, ok := uids[objectKey(obj.APIVersion, obj.Kind, "", obj.Metadata.Name)]; ok {
		uid = u
	} else {
		ns = namespace
		uid = uids[objectKey(obj.APIVersion, obj.Kind, ns, obj.Metadata.Name)]
	}

	address := obj.Metadata.Name
	if ns != "" {
		address = ns + "/" + address
	}
	c := Component{
		Type:       TypePlatform,
		Name:       address,
		Properties: properties(PropType, groupKind(obj.APIVersion, obj.Kind), PropAddress, address),
	}
	if group(obj.APIVersion) == "" && (obj.Kind == "ConfigMap" || obj.Kind == "Secret") {
		c.Type = TypeData
	}
	if uid != "" {
		c.BOMRef = "k8s:uid:" + uid
	}
	var err error
	if c.Hashes, err = ConfigHash(json.RawMessage(raw)); err != nil {
		return Component{}, fmt.Errorf("object %s %s: %w", obj.Kind, address, err)
	}
	return c, nil
}

// liveUIDs maps each live object to its uid. live is one object or a List.
func liveUIDs(live []byte) (map[string]string, error) {
	uids := map[string]string{}
	if len(bytes.TrimSpace(live)) == 0 {
		return uids, nil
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
		if o.Metadata.UID != "" {
			uids[objectKey(o.APIVersion, o.Kind, o.Metadata.Namespace, o.Metadata.Name)] = o.Metadata.UID
		}
	}
	return uids, nil
}

// objectKey identifies an object by group, not version, since the cluster
// may return a different version of the same object than the chart wrote.
func objectKey(apiVersion, kind, namespace, name string) string {
	return group(apiVersion) + "/" + kind + "/" + namespace + "/" + name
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
