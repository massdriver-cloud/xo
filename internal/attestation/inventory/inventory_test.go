package inventory_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"xo/internal/attestation/inventory"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// sha256Of returns the hash a component has when canonical is its
// configuration's canonical JSON.
func sha256Of(canonical string) []inventory.Hash {
	sum := sha256.Sum256([]byte(canonical))
	return []inventory.Hash{{Alg: "SHA-256", Content: hex.EncodeToString(sum[:])}}
}

func props(pairs ...string) []inventory.Property {
	var p []inventory.Property
	for i := 0; i+1 < len(pairs); i += 2 {
		p = append(p, inventory.Property{Name: pairs[i], Value: pairs[i+1]})
	}
	return p
}

func withoutHashes(components []inventory.Component) []inventory.Component {
	out := make([]inventory.Component, len(components))
	for i, c := range components {
		c.Hashes = nil
		out[i] = c
	}
	return out
}

func TestFromTerraformShow(t *testing.T) {
	got, err := inventory.FromTerraformShow(read(t, "terraform-show.json"))
	if err != nil {
		t.Fatal(err)
	}
	const aws = "registry.terraform.io/hashicorp/aws"
	want := []inventory.Component{
		{Type: "platform", BOMRef: "arn:aws:rds:us-east-1:123456789012:db:my-production-db", Name: "aws_db_instance.main",
			Properties: props("massdriver:iac:type", "aws_db_instance", "massdriver:iac:address", "aws_db_instance.main", "massdriver:iac:provider", aws)},
		{Type: "platform", BOMRef: "arn:aws:rds:us-east-1:123456789012:subgrp:my-db-subnet-group", Name: "aws_db_subnet_group.default",
			Properties: props("massdriver:iac:type", "aws_db_subnet_group", "massdriver:iac:address", "aws_db_subnet_group.default", "massdriver:iac:provider", aws)},
		{Type: "platform", BOMRef: "arn:aws:ec2:us-east-1:123456789012:security-group/sg-abc123def456", Name: "aws_security_group.db",
			Properties: props("massdriver:iac:type", "aws_security_group", "massdriver:iac:address", "module.network.aws_security_group.db", "massdriver:iac:provider", aws)},
	}
	if !reflect.DeepEqual(withoutHashes(got), want) {
		t.Errorf("got  %+v\nwant %+v", withoutHashes(got), want)
	}
	for _, c := range got {
		if len(c.Hashes) != 1 {
			t.Errorf("%s: want one hash, got %+v", c.Name, c.Hashes)
		}
	}
}

func TestFromTerraformShow_Keys(t *testing.T) {
	show := `{"values":{"root_module":{"resources":[
		{"address":"aws_s3_bucket.logs[\"audit\"]","mode":"managed","type":"aws_s3_bucket","name":"logs","index":"audit","values":{"id":"audit-logs"}},
		{"address":"aws_subnet.private[2]","mode":"managed","type":"aws_subnet","name":"private","index":2,"values":{"id":"subnet-2"}},
		{"address":"null_resource.wait","mode":"managed","type":"null_resource","name":"wait","values":{}},
		{"address":"data.aws_region.current","mode":"data","type":"aws_region","name":"current","values":{"id":"us-east-1"}}
	]}}}`
	got, err := inventory.FromTerraformShow([]byte(show))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	if want := []string{`aws_s3_bucket.logs["audit"]`, "aws_subnet.private[2]", "null_resource.wait"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
}

func TestFromTerraformShow_CloudID(t *testing.T) {
	for _, tc := range []struct {
		provider, resourceType, values, want string
	}{
		{"registry.terraform.io/hashicorp/aws", "aws_s3_bucket", `{"id":"logs","arn":"arn:aws:s3:::logs"}`, "arn:aws:s3:::logs"},
		{"registry.opentofu.org/hashicorp/aws", "aws_s3_bucket_versioning", `{"id":"logs"}`, ""},
		{"registry.opentofu.org/hashicorp/google", "google_compute_network", `{"id":"projects/p/global/networks/n","self_link":"https://www.googleapis.com/compute/v1/projects/p/global/networks/n"}`, "https://www.googleapis.com/compute/v1/projects/p/global/networks/n"},
		{"registry.opentofu.org/hashicorp/google", "google_pubsub_topic", `{"id":"projects/p/topics/t"}`, "projects/p/topics/t"},
		{"registry.opentofu.org/hashicorp/google-beta", "google_pubsub_topic_iam_member", `{"id":"projects/p/topics/t/roles/pubsub.publisher/user:a@example.com"}`, ""},
		{"registry.opentofu.org/hashicorp/google", "google_project_iam_member", `{"id":"p/roles/viewer/user:a@example.com"}`, ""},
		{"registry.opentofu.org/hashicorp/azurerm", "azurerm_storage_account", `{"id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/a"}`, "/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/a"},
		{"registry.opentofu.org/hashicorp/azurerm", "azurerm_monitor_diagnostic_setting", `{"id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/a|logs"}`, ""},
		{"registry.opentofu.org/azure/azapi", "azapi_resource", `{"id":"/subscriptions/s/resourceGroups/g"}`, "/subscriptions/s/resourceGroups/g"},
		{"registry.opentofu.org/hashicorp/azuread", "azuread_group", `{"id":"/groups/x","object_id":"00000000-0000-0000-0000-000000000001"}`, "00000000-0000-0000-0000-000000000001"},
		{"registry.opentofu.org/oracle/oci", "oci_core_vcn", `{"id":"ocid1.vcn.oc1.iad.abc"}`, "ocid1.vcn.oc1.iad.abc"},
		{"registry.opentofu.org/oracle/oci", "oci_objectstorage_bucket", `{"id":"n/ns/b/logs","bucket_id":"ocid1.bucket.oc1.iad.abc"}`, ""},
		{"registry.opentofu.org/ibm-cloud/ibm", "ibm_is_vpc", `{"id":"r006-abc","crn":"crn:v1:bluemix:public:is:us-south:a/1::vpc:r006-abc"}`, "crn:v1:bluemix:public:is:us-south:a/1::vpc:r006-abc"},
		{"registry.opentofu.org/digitalocean/digitalocean", "digitalocean_droplet", `{"id":"123","urn":"do:droplet:123"}`, "do:droplet:123"},
		{"registry.opentofu.org/digitalocean/digitalocean", "digitalocean_record", `{"id":"456"}`, ""},
		{"registry.opentofu.org/integrations/github", "github_repository", `{"id":"app","node_id":"R_kgDOabc"}`, "R_kgDOabc"},
		{"registry.opentofu.org/vmware/vsphere", "vsphere_virtual_machine", `{"id":"4211-uuid","moid":"vm-123"}`, "vm-123"},
		{"registry.opentofu.org/cloudflare/cloudflare", "cloudflare_zone", `{"id":"023e105f4ecef8ad9ca31a8372d0c353"}`, "023e105f4ecef8ad9ca31a8372d0c353"},
		{"registry.opentofu.org/cloudflare/cloudflare", "cloudflare_zone_setting", `{"id":"always_use_https"}`, ""},
		{"registry.terraform.io/DataDog/datadog", "datadog_monitor", `{"id":"12345"}`, "12345"},
		{"registry.opentofu.org/massdriver-cloud/massdriver", "massdriver_resource", `{"id":"awstest-staging-s3original.bucket"}`, "awstest-staging-s3original.bucket"},
		{"registry.opentofu.org/massdriver-cloud/massdriver", "massdriver_resource_grant", `{"id":"awstest-staging-s3original.bucket/g1"}`, ""},
		{"registry.opentofu.org/hashicorp/kubernetes", "kubernetes_manifest", `{"manifest":{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"my-app","namespace":"production"}},"object":{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"my-app","namespace":"production","uid":"u"}}}`, "apps/Deployment:production/my-app"},
		{"registry.opentofu.org/hashicorp/kubernetes", "kubernetes_manifest", `{"manifest":{"apiVersion":"rbac.authorization.k8s.io/v1","kind":"ClusterRole","metadata":{"name":"reader"}},"object":null}`, "rbac.authorization.k8s.io/ClusterRole:reader"},
		{"registry.opentofu.org/hashicorp/kubernetes", "kubernetes_deployment_v1", `{"id":"production/my-app","metadata":[{"name":"my-app","namespace":"production","uid":"3f2a9c1e"}]}`, "kubernetes_deployment_v1:production/my-app"},
		{"registry.opentofu.org/hashicorp/kubernetes", "kubernetes_cluster_role_v1", `{"id":"reader","metadata":[{"name":"reader","namespace":"","uid":"9d8c7b6a"}]}`, "kubernetes_cluster_role_v1:reader"},
		{"registry.opentofu.org/hashicorp/kubernetes", "kubernetes_config_map_v1_data", `{"id":"production/settings","metadata":[{"name":"settings","namespace":"production"}]}`, ""},
		{"registry.opentofu.org/hashicorp/random", "random_password", `{"id":"none"}`, ""},
		{"registry.opentofu.org/mongodb/mongodbatlas", "mongodbatlas_project", `{"id":"5f1e2d3c4b5a69788f9e0d1c"}`, ""},
	} {
		show := fmt.Sprintf(`{"values":{"root_module":{"resources":[{"address":"%[2]s.x","mode":"managed","type":"%[2]s","name":"x","provider_name":"%[1]s","values":%[3]s}]}}}`, tc.provider, tc.resourceType, tc.values)
		got, err := inventory.FromTerraformShow([]byte(show))
		if err != nil {
			t.Fatalf("%s: %v", tc.resourceType, err)
		}
		if got[0].BOMRef != tc.want {
			t.Errorf("%s %s: bom-ref = %q, want %q", tc.provider, tc.resourceType, got[0].BOMRef, tc.want)
		}
	}
}

func TestFromTerraformShow_HashIsCanonical(t *testing.T) {
	show := `{"values":{"root_module":{"resources":[
		{"address":"aws_db_instance.main","mode":"managed","type":"aws_db_instance","name":"main",
		 "values":{"password": "hunter2", "id":"db-1", "allocated_storage": 20.0, "tags":{"b":"2","a":"1"}}}
	]}}}`
	got, err := inventory.FromTerraformShow([]byte(show))
	if err != nil {
		t.Fatal(err)
	}
	want := sha256Of(`{"allocated_storage":20,"id":"db-1","password":"hunter2","tags":{"a":"1","b":"2"}}`)
	if !reflect.DeepEqual(got[0].Hashes, want) {
		t.Errorf("hashes = %+v, want %+v", got[0].Hashes, want)
	}
}

func TestFromTerraformShow_Empty(t *testing.T) {
	got, err := inventory.FromTerraformShow([]byte(`{"format_version":"1.0"}`))
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got (%v, %v), want an empty, non-nil list", got, err)
	}
}

func TestFromHelmManifest(t *testing.T) {
	manifest := string(read(t, "helm-manifest.yaml")) + `
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: reader
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: settings
---
apiVersion: v1
kind: Secret
metadata:
  name: creds
  namespace: production
stringData:
  password: hunter2
`
	live := `{"apiVersion":"v1","kind":"List","items":[
		{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"my-app","namespace":"production","uid":"uid-deploy"}},
		{"apiVersion":"rbac.authorization.k8s.io/v1","kind":"ClusterRole","metadata":{"name":"reader","uid":"uid-role"}},
		{"apiVersion":"v1","kind":"Secret","metadata":{"name":"creds","namespace":"production","uid":"uid-secret"}}
	]}`
	got, err := inventory.FromHelmManifest([]byte(manifest), []byte(live), "default")
	if err != nil {
		t.Fatal(err)
	}
	want := []inventory.Component{
		{Type: "platform", BOMRef: "apps/Deployment:production/my-app", Name: "production/my-app",
			Properties: props("massdriver:iac:type", "apps/Deployment", "massdriver:iac:address", "production/my-app")},
		{Type: "platform", BOMRef: "Service:production/my-app", Name: "production/my-app",
			Properties: props("massdriver:iac:type", "Service", "massdriver:iac:address", "production/my-app")},
		{Type: "platform", BOMRef: "rbac.authorization.k8s.io/ClusterRole:reader", Name: "reader",
			Properties: props("massdriver:iac:type", "rbac.authorization.k8s.io/ClusterRole", "massdriver:iac:address", "reader")},
		{Type: "data", BOMRef: "ConfigMap:default/settings", Name: "default/settings",
			Properties: props("massdriver:iac:type", "ConfigMap", "massdriver:iac:address", "default/settings")},
		{Type: "data", BOMRef: "Secret:production/creds", Name: "production/creds",
			Properties: props("massdriver:iac:type", "Secret", "massdriver:iac:address", "production/creds")},
	}
	if !reflect.DeepEqual(withoutHashes(got), want) {
		t.Errorf("got  %+v\nwant %+v", withoutHashes(got), want)
	}
	secret := sha256Of(`{"apiVersion":"v1","kind":"Secret","metadata":{"name":"creds","namespace":"production"},"stringData":{"password":"hunter2"}}`)
	if !reflect.DeepEqual(got[4].Hashes, secret) {
		t.Errorf("secret hashes = %+v, want %+v", got[4].Hashes, secret)
	}
}

func TestFromHelmManifest_NoLiveObjects(t *testing.T) {
	got, err := inventory.FromHelmManifest(read(t, "helm-manifest.yaml"), nil, "default")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].BOMRef != "apps/Deployment:production/my-app" || len(got[0].Hashes) != 1 {
		t.Errorf("got %+v, want two components with hashes and bom-refs", got)
	}
}

func TestFromHelmManifest_RepeatedKeys(t *testing.T) {
	manifest := `apiVersion: v1
kind: ConfigMap
metadata:
  name: first
  labels:
    app: a
    app: b
  name: last
`
	got, err := inventory.FromHelmManifest([]byte(manifest), nil, "default")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].BOMRef != "ConfigMap:default/last" {
		t.Errorf("got %+v, want ConfigMap:default/last", got)
	}
}

func TestFromAzureStack(t *testing.T) {
	got, err := inventory.FromAzureStack(read(t, "az-stack.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []inventory.Component{{
		Type:       "platform",
		BOMRef:     "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/azure-staging-xxxx/providers/Microsoft.Storage/storageAccounts/azurestagingxxxx",
		Name:       "azurestagingxxxx",
		Properties: props("massdriver:iac:type", "Microsoft.Storage/storageAccounts"),
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestFromAzureStack_NestedAndDetached(t *testing.T) {
	stack := `{"resources":[
		{"id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Sql/servers/srv/databases/db","status":"managed"},
		{"id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/old","status":"detached"}
	]}`
	got, err := inventory.FromAzureStack([]byte(stack), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "srv/db" || got[0].Properties[0].Value != "Microsoft.Sql/servers/databases" {
		t.Errorf("got %+v, want only the managed database", got)
	}
}

func TestFromAzureStack_Snapshot(t *testing.T) {
	got, err := inventory.FromAzureStack(read(t, "az-stack.json"), read(t, "bicep-snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := sha256Of(`{"apiVersion":"2021-04-01","id":"/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/azure-staging-xxxx/providers/Microsoft.Storage/storageAccounts/azurestagingxxxx",` +
		`"kind":"StorageV2","location":"eastus","name":"azurestagingxxxx","sku":{"name":"PREMIUM_LRS"},` +
		`"tags":{"managed-by":"massdriver","md-bundle":"azure-storage-account-bicep@0.0.0","md-component":"xxx","md-environment":"staging","md-instance":"azure-staging-xxx","md-project":"azure","md-repo":"azure-storage-account-bicep"},` +
		`"type":"Microsoft.Storage/storageAccounts"}`)
	if len(got) != 1 || !reflect.DeepEqual(got[0].Hashes, want) {
		t.Errorf("got %+v, want one component with hash %+v", got, want)
	}
}

func TestFromAzureStack_SnapshotMatchesAnyCase(t *testing.T) {
	stack := `{"resources":[{"id":"/subscriptions/s/resourceGroups/G/providers/Microsoft.Storage/storageAccounts/a","status":"managed"},` +
		`{"id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/b","status":"managed"}]}`
	snapshot := `{"predictedResources":[{"id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/A","kind":"StorageV2"}]}`
	got, err := inventory.FromAzureStack([]byte(stack), []byte(snapshot))
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0].Hashes) != 1 || got[1].Hashes != nil {
		t.Errorf("got %+v, want a hash on a only", got)
	}
}

func TestNew(t *testing.T) {
	at := time.Date(2026, 12, 3, 20, 12, 0, 0, time.FixedZone("x", 3600))
	bom := inventory.New("opentofu", "1.10.6", at, []inventory.Component{
		{Type: "platform", BOMRef: "/subscriptions/s/resourceGroups/g/providers/Microsoft.Network/virtualNetworks/v/subnets/a", Name: "azurerm_subnet.a"},
		{Type: "platform", BOMRef: "/subscriptions/s/resourceGroups/g/providers/Microsoft.Network/virtualNetworks/v/subnets/a", Name: "azurerm_subnet_network_security_group_association.a"},
	})
	got, err := json.Marshal(bom)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"bomFormat":"CycloneDX","specVersion":"1.6",` +
		`"metadata":{"timestamp":"2026-12-03T19:12:00Z","tools":{"components":[{"type":"application","name":"opentofu","version":"1.10.6"}]}},` +
		`"components":[` +
		`{"type":"platform","bom-ref":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Network/virtualNetworks/v/subnets/a","name":"azurerm_subnet.a"},` +
		`{"type":"platform","name":"azurerm_subnet_network_security_group_association.a","properties":[{"name":"massdriver:iac:id","value":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Network/virtualNetworks/v/subnets/a"}]}]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestNew_Empty(t *testing.T) {
	got, err := json.Marshal(inventory.New("helm", "", time.Unix(0, 0), nil))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Components json.RawMessage `json:"components"`
	}
	if err := json.Unmarshal(got, &decoded); err != nil || string(decoded.Components) != "[]" {
		t.Errorf("components = %s, want []", decoded.Components)
	}
}
