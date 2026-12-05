package inventory

import (
	"regexp"
	"strconv"
	"strings"
)

// idAttr is an attribute of a resource that holds its cloud ID, the ID the
// platform itself gives the resource, when valid accepts the value.
type idAttr struct {
	path  string
	valid func(string) bool
}

// cloudIDs lists, for each provider by namespace and type, the attributes
// that hold a resource's cloud ID, in order. Terraform's own `id` is
// whatever the provider uses to read the resource back: for many providers
// it is a name, or made up for a resource that only configures or attaches
// others, such as aws_s3_bucket_versioning or a policy attachment. So `id`
// is listed only for providers whose `id` is the platform's, and with a
// check of its format where settings resources use another.
var cloudIDs = map[string][]idAttr{
	"hashicorp/aws":               {{path: "arn"}},
	"hashicorp/google":            googleIDs,
	"hashicorp/google-beta":       googleIDs,
	"hashicorp/azurerm":           azureIDs,
	"azure/azapi":                 azureIDs,
	"hashicorp/azuread":           {{path: "object_id"}},
	"oracle/oci":                  {{path: "id", valid: prefixed("ocid1.")}},
	"ibm-cloud/ibm":               {{path: "crn"}, {path: "id", valid: prefixed("crn:")}},
	"digitalocean/digitalocean":   {{path: "urn"}},
	"integrations/github":         {{path: "node_id"}},
	"hashicorp/vsphere":           {{path: "moid"}},
	"vmware/vsphere":              {{path: "moid"}},
	"cloudflare/cloudflare":       {{path: "id", valid: regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString}},
	"datadog/datadog":             {{path: "id"}},
	"massdriver-cloud/massdriver": {{path: "id", valid: func(id string) bool { return !strings.Contains(id, "/") }}},
}

// googleIDs takes a resource's self link, or its relative resource name,
// except for an IAM member or binding, whose ID is the name of the resource
// it grants a role on followed by the role.
var googleIDs = []idAttr{
	{path: "self_link"},
	{path: "id", valid: func(id string) bool {
		return prefixed("projects/", "folders/", "organizations/", "billingAccounts/")(id) && !strings.Contains(id, "/roles/")
	}},
}

// azureIDs takes a resource's Azure resource ID. A diagnostic setting's ID
// joins the ID of the resource it is on and its name with "|".
var azureIDs = []idAttr{{path: "id", valid: func(id string) bool {
	return strings.HasPrefix(strings.ToLower(id), "/subscriptions/") && !strings.Contains(id, "|")
}}}

func prefixed(prefixes ...string) func(string) bool {
	return func(id string) bool {
		for _, p := range prefixes {
			if strings.HasPrefix(id, p) {
				return true
			}
		}
		return false
	}
}

// cloudID returns a resource's cloud ID, or "" when its provider isn't known
// or the resource has none.
func cloudID(providerName, resourceType string, values map[string]any) string {
	provider := providerKey(providerName)
	if provider == "hashicorp/kubernetes" {
		return k8sCloudID(resourceType, values)
	}
	for _, a := range cloudIDs[provider] {
		if id, ok := lookup(values, a.path).(string); ok && id != "" && (a.valid == nil || a.valid(id)) {
			return id
		}
	}
	return ""
}

// providerKey returns a provider's namespace and type, in lower case, from
// its source address, such as registry.opentofu.org/hashicorp/aws.
func providerKey(providerName string) string {
	parts := strings.Split(strings.ToLower(providerName), "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

// k8sCloudID returns a Kubernetes object's group, kind, namespace and name,
// as Helm objects have, for a kubernetes_manifest, whose values hold the
// object. The provider's other resources don't hold their kind, so their
// resource type stands in for it. A resource with no uid, such as
// kubernetes_labels, sets fields of an object it doesn't manage, and has no
// cloud ID.
func k8sCloudID(resourceType string, values map[string]any) string {
	if resourceType == "kubernetes_manifest" {
		for _, key := range []string{"object", "manifest"} {
			obj, _ := values[key].(map[string]any)
			apiVersion, _ := obj["apiVersion"].(string)
			kind, _ := obj["kind"].(string)
			name, _ := lookup(obj, "metadata.name").(string)
			namespace, _ := lookup(obj, "metadata.namespace").(string)
			if kind != "" && name != "" {
				return k8sID(apiVersion, kind, namespace, name)
			}
		}
		return ""
	}
	if uid, _ := lookup(values, "metadata.0.uid").(string); uid == "" {
		return ""
	}
	name, _ := lookup(values, "metadata.0.name").(string)
	namespace, _ := lookup(values, "metadata.0.namespace").(string)
	if name == "" {
		return ""
	}
	return resourceType + ":" + k8sAddress(namespace, name)
}

// lookup follows a dotted path through objects and, by index, lists.
func lookup(v any, path string) any {
	for _, key := range strings.Split(path, ".") {
		switch node := v.(type) {
		case map[string]any:
			v = node[key]
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(node) {
				return nil
			}
			v = node[i]
		default:
			return nil
		}
	}
	return v
}
