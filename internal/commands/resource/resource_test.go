package resource

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/provisioning/resources"
	"github.com/stretchr/testify/require"
)

type fakeAPI struct {
	existing []resources.Resource
	created  []resources.ResourceInput
	deleted  []string
}

func (f *fakeAPI) CreateResource(_ context.Context, in *resources.ResourceInput) (*resources.Resource, error) {
	f.created = append(f.created, *in)
	return &resources.Resource{ID: "inst." + in.Field, Field: in.Field}, nil
}

func (f *fakeAPI) DeleteResource(_ context.Context, id string) error {
	f.deleted = append(f.deleted, id)
	return nil
}

func (f *fakeAPI) ListResources(context.Context) ([]resources.Resource, error) {
	return f.existing, nil
}

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

const testBundle = `name: example
steps:
  - path: src
    provisioner: opentofu
    resources:
      database:
        template: '{host: .outputs.host, region: .params.region}'
resources:
  database:
    resource_type: postgres
`

func stepOptions(t *testing.T) StepOptions {
	dir := t.TempDir()
	writeFile(t, dir, "massdriver.yaml", testBundle)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "src"), 0o755))
	return StepOptions{InstanceID: "inst", StepPath: "src", BundleDir: dir}
}

func provisionOptions(t *testing.T, params string) ProvisionOptions {
	dir := t.TempDir()
	return ProvisionOptions{
		StepOptions: stepOptions(t),
		Outputs:     writeFile(t, dir, "outputs.json", `{"host": "db.example.com"}`),
		NameFormat:  DefaultNameFormat,
		Params:      writeFile(t, dir, "params.json", params),
		Connections: writeFile(t, dir, "connections.json", `{}`),
		Envs:        writeFile(t, dir, "envs.json", `{}`),
		Secrets:     writeFile(t, dir, "secrets.json", `{}`),
	}
}

func TestRunPublish(t *testing.T) {
	api := &fakeAPI{}
	file := writeFile(t, t.TempDir(), "resource.json", `{"host": "db.example.com"}`)
	require.NoError(t, RunPublish(t.Context(), api, PublishOptions{InstanceID: "inst", File: file, Field: "database", Name: "Database"}))
	require.Len(t, api.created, 1)
	require.Equal(t, "database", api.created[0].Field)
	require.Equal(t, "Database", api.created[0].Name)
	require.Equal(t, map[string]any{"host": "db.example.com"}, api.created[0].Payload)
}

func TestRunPublish_InvalidFile(t *testing.T) {
	dir := t.TempDir()
	err := RunPublish(t.Context(), &fakeAPI{}, PublishOptions{File: filepath.Join(dir, "missing.json")})
	require.ErrorContains(t, err, "unable to read resource file")

	err = RunPublish(t.Context(), &fakeAPI{}, PublishOptions{File: writeFile(t, dir, "bad.json", `{not json`)})
	require.ErrorContains(t, err, "unable to unmarshal resource bytes")
}

func TestRunDelete(t *testing.T) {
	tests := []struct {
		name        string
		opts        DeleteOptions
		packageName string
		want        string
	}{
		{"id", DeleteOptions{InstanceID: "inst", ID: "other.field", Field: "database"}, "", "other.field"},
		{"instance and field", DeleteOptions{InstanceID: "inst", Field: "database"}, "", "inst.database"},
		{"package name", DeleteOptions{Field: "database"}, "proj-env-app-abcd", "proj-env-app.database"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MASSDRIVER_PACKAGE_NAME", tt.packageName)
			api := &fakeAPI{}
			require.NoError(t, RunDelete(t.Context(), api, tt.opts))
			require.Equal(t, []string{tt.want}, api.deleted)
		})
	}
}

func TestRunDelete_NoInstance(t *testing.T) {
	t.Setenv("MASSDRIVER_PACKAGE_NAME", "")
	err := RunDelete(t.Context(), &fakeAPI{}, DeleteOptions{Field: "database"})
	require.ErrorContains(t, err, "id field not set")
}

func TestRunProvision(t *testing.T) {
	api := &fakeAPI{existing: []resources.Resource{{ID: "inst.old", Field: "old"}}}
	require.NoError(t, RunProvision(t.Context(), api, provisionOptions(t, `{"region": "us-east-1"}`)))
	require.Len(t, api.created, 1)
	require.Equal(t, map[string]any{"host": "db.example.com", "region": "us-east-1"}, api.created[0].Payload)
	require.Equal(t, []string{"inst.old"}, api.deleted)
}

func TestRunProvision_NullParams(t *testing.T) {
	api := &fakeAPI{}
	require.NoError(t, RunProvision(t.Context(), api, provisionOptions(t, `null`)))
	require.Equal(t, map[string]any{"host": "db.example.com", "region": nil}, api.created[0].Payload)
}

func TestRunProvision_InvalidInputs(t *testing.T) {
	err := RunProvision(t.Context(), &fakeAPI{}, provisionOptions(t, `["us-east-1"]`))
	require.ErrorContains(t, err, "unable to read params")
	require.ErrorContains(t, err, "must contain a JSON object")

	opts := provisionOptions(t, `{}`)
	opts.Outputs = writeFile(t, t.TempDir(), "outputs.json", `{not json`)
	err = RunProvision(t.Context(), &fakeAPI{}, opts)
	require.ErrorContains(t, err, "unable to read outputs")
}

func TestRunProvision_NoStep(t *testing.T) {
	opts := provisionOptions(t, `{}`)
	opts.StepPath = ""
	require.ErrorContains(t, RunProvision(t.Context(), &fakeAPI{}, opts), "MASSDRIVER_STEP_PATH is not set")

	opts = provisionOptions(t, `{}`)
	opts.BundleDir = t.TempDir()
	require.ErrorContains(t, RunProvision(t.Context(), &fakeAPI{}, opts), "unable to parse massdriver.yaml")
}

func TestRunDecommission(t *testing.T) {
	api := &fakeAPI{existing: []resources.Resource{{ID: "inst.database", Field: "database"}}}
	require.NoError(t, RunDecommission(t.Context(), api, stepOptions(t)))
	require.Equal(t, []string{"inst.database"}, api.deleted)
}

func TestReadJSON(t *testing.T) {
	dir := t.TempDir()
	got, err := readJSON(writeFile(t, dir, "object.json", `{"url": "https://example.com"}`))
	require.NoError(t, err)
	require.Equal(t, map[string]any{"url": "https://example.com"}, got)

	got, err = readJSON(writeFile(t, dir, "array.json", `[{"kind": "Service"}]`))
	require.NoError(t, err)
	require.Equal(t, []any{map[string]any{"kind": "Service"}}, got)

	_, err = readJSON(writeFile(t, dir, "bad.json", `{not json`))
	require.ErrorContains(t, err, "is not valid JSON")
}

func TestReadJSONObject(t *testing.T) {
	dir := t.TempDir()
	got, err := readJSONObject(writeFile(t, dir, "object.json", `{"region": "us-east-1"}`))
	require.NoError(t, err)
	require.Equal(t, map[string]any{"region": "us-east-1"}, got)

	got, err = readJSONObject(writeFile(t, dir, "null.json", `null`))
	require.NoError(t, err)
	require.Equal(t, map[string]any{}, got)

	for _, content := range []string{`[{"region": "us-east-1"}]`, `"us-east-1"`, `1`} {
		_, err := readJSONObject(writeFile(t, dir, "other.json", content))
		require.ErrorContains(t, err, "must contain a JSON object", "content: %s", content)
	}
}
