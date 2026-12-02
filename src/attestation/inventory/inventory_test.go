package inventory_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"xo/src/attestation/inventory"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestFromTerraformShow(t *testing.T) {
	got, err := inventory.FromTerraformShow(read(t, "terraform-show.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := []inventory.Resource{
		{Type: "aws_db_instance", Name: "main", ID: "my-production-db"},
		{Type: "aws_db_subnet_group", Name: "default", ID: "my-db-subnet-group"},
		{Type: "aws_security_group", Name: "module.network.db", ID: "sg-abc123def456"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestFromTerraformShow_KeysAndARN(t *testing.T) {
	show := `{"values":{"root_module":{"resources":[
		{"mode":"managed","type":"aws_s3_bucket","name":"logs","index":"audit","values":{"id":"audit-logs","arn":"arn:aws:s3:::audit-logs"}},
		{"mode":"managed","type":"aws_subnet","name":"private","index":2,"values":{"id":"subnet-2"}},
		{"mode":"managed","type":"null_resource","name":"wait","values":{}}
	]}}}`
	got, err := inventory.FromTerraformShow([]byte(show))
	if err != nil {
		t.Fatal(err)
	}
	want := []inventory.Resource{
		{Type: "aws_s3_bucket", Name: "logs", ID: "arn:aws:s3:::audit-logs", Key: "audit"},
		{Type: "aws_subnet", Name: "private", ID: "subnet-2", Key: 2},
		{Type: "null_resource", Name: "wait"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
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
`
	got, err := inventory.FromHelmManifest([]byte(manifest), "default")
	if err != nil {
		t.Fatal(err)
	}
	want := []inventory.Resource{
		{Type: "Deployment.apps", Name: "my-app", ID: "production/my-app"},
		{Type: "Service", Name: "my-app", ID: "production/my-app"},
		{Type: "ClusterRole.rbac.authorization.k8s.io", Name: "reader", ID: "default/reader"},
		{Type: "ConfigMap", Name: "settings", ID: "default/settings"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestFromAzureStack(t *testing.T) {
	got, err := inventory.FromAzureStack(read(t, "az-stack.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := []inventory.Resource{{
		Type: "Microsoft.Storage/storageAccounts",
		Name: "azurestagingxxxx",
		ID:   "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/azure-staging-xxxx/providers/Microsoft.Storage/storageAccounts/azurestagingxxxx",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestFromAzureStack_NestedAndDetached(t *testing.T) {
	stack := `{"resources":[
		{"id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Sql/servers/srv/databases/db","status":"managed"},
		{"id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Storage/storageAccounts/old","status":"detached"}
	]}`
	got, err := inventory.FromAzureStack([]byte(stack))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Type != "Microsoft.Sql/servers/databases" || got[0].Name != "srv/db" {
		t.Errorf("got %+v, want only the managed database", got)
	}
}

func TestPredicateJSON(t *testing.T) {
	p := inventory.Predicate{
		Tool:      "opentofu",
		Source:    inventory.Source("terraform.tfstate", "application/json", []byte("state")),
		Resources: []inventory.Resource{{Type: "aws_subnet", Name: "private", Key: 0}},
	}
	got, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"tool":"opentofu","source":{"name":"terraform.tfstate","digest":{"sha256":"4ba69735ca53765ed6a709edb56c6ea236b7193a3b29a6b390c346f0f4340e4e"},"mediaType":"application/json"},"resources":[{"type":"aws_subnet","name":"private","key":0}]}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
