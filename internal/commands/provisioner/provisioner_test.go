package provisioner_test

import (
	"os"
	"path/filepath"
	"testing"

	"xo/internal/commands/provisioner"

	"github.com/stretchr/testify/require"
)

func setSpec(t *testing.T) {
	t.Setenv("MASSDRIVER_DEPLOYMENT_ID", "dep-1")
	t.Setenv("MASSDRIVER_ORGANIZATION_ID", "org")
	t.Setenv("MASSDRIVER_TOKEN", "token")
	t.Setenv("MASSDRIVER_INSTANCE_ID", "proj-env-app")
	t.Setenv("MASSDRIVER_URL", "https://api.example.com")
}

func TestRunTerraformBackendHTTP(t *testing.T) {
	setSpec(t)
	dir := t.TempDir()
	t.Chdir(dir)
	output := filepath.Join(dir, "backend.tf.json")

	require.NoError(t, provisioner.RunTerraformBackendHTTP(t.Context(), output, "src"))
	got, err := os.ReadFile(output)
	require.NoError(t, err)
	require.Contains(t, string(got), `"address": "https://api.example.com/state/proj-env-app/src"`)
}

func TestRunTerraformBackendHTTP_ExistingBackend(t *testing.T) {
	setSpec(t)
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile("main.tf", []byte("terraform {\n  backend \"s3\" {}\n}\n"), 0o600))

	require.NoError(t, provisioner.RunTerraformBackendHTTP(t.Context(), "backend.tf.json", "src"))
	_, err := os.Stat("backend.tf.json")
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestRunTerraformBackendHTTP_NoSpec(t *testing.T) {
	t.Setenv("MASSDRIVER_DEPLOYMENT_ID", "")
	t.Chdir(t.TempDir())
	require.ErrorContains(t, provisioner.RunTerraformBackendHTTP(t.Context(), "backend.tf.json", "src"), "read Massdriver specification")
}
