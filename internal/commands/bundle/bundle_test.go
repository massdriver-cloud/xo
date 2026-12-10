package bundle_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"xo/internal/commands/bundle"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/require"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/content/memory"
)

type fakeAPI struct {
	repos map[string]oras.Target
}

func (f fakeAPI) Target(name string) (oras.Target, error) {
	if repo, ok := f.repos[name]; ok {
		return repo, nil
	}
	return nil, errors.New("not found")
}

func bundleRepo(t *testing.T, version string) oras.Target {
	t.Helper()
	ctx := t.Context()
	repo := memory.New()
	data := []byte("name: example\n")
	layer := content.NewDescriptorFromBytes("application/octet-stream", data)
	layer.Annotations = map[string]string{ocispec.AnnotationTitle: "massdriver.yaml"}
	require.NoError(t, repo.Push(ctx, layer, bytes.NewReader(data)))
	manifest, err := oras.PackManifest(ctx, repo, oras.PackManifestVersion1_1, "application/vnd.massdriver.bundle.v1+json", oras.PackManifestOptions{Layers: []ocispec.Descriptor{layer}})
	require.NoError(t, err)
	require.NoError(t, repo.Tag(ctx, manifest, version))
	return repo
}

func TestRunPull(t *testing.T) {
	dir := t.TempDir()
	api := fakeAPI{repos: map[string]oras.Target{"example": bundleRepo(t, "1.0.0")}}
	require.NoError(t, bundle.RunPull(t.Context(), api, bundle.PullOptions{Name: "example", Version: "1.0.0", Dir: dir}))
	got, err := os.ReadFile(filepath.Join(dir, "massdriver.yaml"))
	require.NoError(t, err)
	require.Equal(t, "name: example\n", string(got))
}

func TestRunPull_Errors(t *testing.T) {
	api := fakeAPI{repos: map[string]oras.Target{"example": bundleRepo(t, "1.0.0")}}
	err := bundle.RunPull(t.Context(), api, bundle.PullOptions{Name: "missing", Version: "1.0.0", Dir: t.TempDir()})
	require.ErrorContains(t, err, "get bundle repository")

	err = bundle.RunPull(t.Context(), api, bundle.PullOptions{Name: "example", Version: "2.0.0", Dir: t.TempDir()})
	require.Error(t, err)
}
