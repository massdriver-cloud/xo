package inventory_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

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
		{Type: "platform", BOMRef: "my-production-db", Name: "aws_db_instance.main",
			Properties: props("massdriver:iac:type", "aws_db_instance", "massdriver:iac:address", "aws_db_instance.main", "massdriver:iac:provider", aws)},
		{Type: "platform", BOMRef: "my-db-subnet-group", Name: "aws_db_subnet_group.default",
			Properties: props("massdriver:iac:type", "aws_db_subnet_group", "massdriver:iac:address", "aws_db_subnet_group.default", "massdriver:iac:provider", aws)},
		{Type: "platform", BOMRef: "sg-abc123def456", Name: "aws_security_group.db",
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

func TestFromTerraformShow_KeysAndARN(t *testing.T) {
	show := `{"values":{"root_module":{"resources":[
		{"address":"aws_s3_bucket.logs[\"audit\"]","mode":"managed","type":"aws_s3_bucket","name":"logs","index":"audit","values":{"id":"audit-logs","arn":"arn:aws:s3:::audit-logs"}},
		{"address":"aws_subnet.private[2]","mode":"managed","type":"aws_subnet","name":"private","index":2,"values":{"id":"subnet-2"}},
		{"address":"null_resource.wait","mode":"managed","type":"null_resource","name":"wait","values":{}},
		{"address":"data.aws_region.current","mode":"data","type":"aws_region","name":"current","values":{"id":"us-east-1"}}
	]}}}`
	got, err := inventory.FromTerraformShow([]byte(show))
	if err != nil {
		t.Fatal(err)
	}
	var names, refs []string
	for _, c := range got {
		names = append(names, c.Name)
		refs = append(refs, c.BOMRef)
	}
	if want := []string{`aws_s3_bucket.logs["audit"]`, "aws_subnet.private[2]", "null_resource.wait"}; !reflect.DeepEqual(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
	if want := []string{"arn:aws:s3:::audit-logs", "subnet-2", ""}; !reflect.DeepEqual(refs, want) {
		t.Errorf("bom-refs = %q, want %q", refs, want)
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
		{Type: "platform", BOMRef: "k8s:uid:uid-deploy", Name: "production/my-app",
			Properties: props("massdriver:iac:type", "apps/v1 Deployment", "massdriver:iac:address", "production/my-app")},
		{Type: "platform", Name: "production/my-app",
			Properties: props("massdriver:iac:type", "v1 Service", "massdriver:iac:address", "production/my-app")},
		{Type: "platform", BOMRef: "k8s:uid:uid-role", Name: "reader",
			Properties: props("massdriver:iac:type", "rbac.authorization.k8s.io/v1 ClusterRole", "massdriver:iac:address", "reader")},
		{Type: "data", Name: "default/settings",
			Properties: props("massdriver:iac:type", "v1 ConfigMap", "massdriver:iac:address", "default/settings")},
		{Type: "data", BOMRef: "k8s:uid:uid-secret", Name: "production/creds",
			Properties: props("massdriver:iac:type", "v1 Secret", "massdriver:iac:address", "production/creds")},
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
	if len(got) != 2 || got[0].BOMRef != "" || got[0].Name != "production/my-app" || len(got[0].Hashes) != 1 {
		t.Errorf("got %+v, want two components with hashes and no bom-ref", got)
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
		{Type: "platform", BOMRef: "logs", Name: "aws_s3_bucket_versioning.logs"},
		{Type: "platform", BOMRef: "logs", Name: "aws_s3_bucket_policy.logs"},
		{Type: "platform", BOMRef: "arn:aws:s3:::logs", Name: "aws_s3_bucket.logs"},
	})
	got, err := json.Marshal(bom)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"bomFormat":"CycloneDX","specVersion":"1.6",` +
		`"metadata":{"timestamp":"2026-12-03T19:12:00Z","tools":{"components":[{"type":"application","name":"opentofu","version":"1.10.6"}]}},` +
		`"components":[` +
		`{"type":"platform","name":"aws_s3_bucket_versioning.logs","properties":[{"name":"massdriver:iac:id","value":"logs"}]},` +
		`{"type":"platform","name":"aws_s3_bucket_policy.logs","properties":[{"name":"massdriver:iac:id","value":"logs"}]},` +
		`{"type":"platform","bom-ref":"arn:aws:s3:::logs","name":"aws_s3_bucket.logs"}]}`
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
