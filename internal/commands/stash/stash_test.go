package stash_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"testing"
	"time"

	"xo/internal/commands/stash"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/gql"
	sdkstash "github.com/massdriver-cloud/massdriver-sdk-go/massdriver/platform/stash"
	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/platform/types"
	"github.com/stretchr/testify/require"
)

type fakeAPI struct {
	entries   map[string]types.StashEntry
	setInput  sdkstash.SetInput
	setScope  sdkstash.Scope
	deleteErr error
	listErr   error
}

func (f *fakeAPI) Get(_ context.Context, scope sdkstash.Scope, key string) (*types.StashEntry, error) {
	e, ok := f.entries[key]
	if !ok {
		return nil, fmt.Errorf("get stash entry %s in %s: %w", key, scope, gql.ErrNotFound)
	}
	return &e, nil
}

func (f *fakeAPI) Iter(_ context.Context, _ sdkstash.Scope, _ sdkstash.ListInput) iter.Seq2[types.StashEntry, error] {
	return func(yield func(types.StashEntry, error) bool) {
		if f.listErr != nil {
			yield(types.StashEntry{}, f.listErr)
			return
		}
		for _, key := range []string{"a", "b", "c"} {
			if e, ok := f.entries[key]; ok && !yield(e, nil) {
				return
			}
		}
	}
}

func (f *fakeAPI) Set(_ context.Context, scope sdkstash.Scope, key string, input sdkstash.SetInput) (*types.StashEntry, error) {
	f.setScope, f.setInput = scope, input
	return &types.StashEntry{Key: key, Value: &input.Value}, nil
}

func (f *fakeAPI) Delete(_ context.Context, _ sdkstash.Scope, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.entries[key]; !ok {
		return gql.NewMutationFailedError("delete stash entry", []gql.MutationMessage{{Message: "Stash entry not found"}})
	}
	delete(f.entries, key)
	return nil
}

func ptr(s string) *string { return &s }

var instance = sdkstash.Scope{Kind: sdkstash.ScopeInstance, ID: "proj-env-app"}

func TestResolveScope(t *testing.T) {
	env := stash.Env{InstanceID: "proj-env-app", DeploymentID: "6f1b4b0a-0000-4000-8000-000000000000"}

	scope, err := stash.ResolveScope("", env)
	require.NoError(t, err)
	require.Equal(t, instance, scope)

	scope, err = stash.ResolveScope("deployment", env)
	require.NoError(t, err)
	require.Equal(t, sdkstash.Scope{Kind: sdkstash.ScopeDeployment, ID: env.DeploymentID}, scope)

	_, err = stash.ResolveScope("instance", stash.Env{DeploymentID: env.DeploymentID})
	require.ErrorContains(t, err, "MASSDRIVER_INSTANCE_ID")

	_, err = stash.ResolveScope("environment", env)
	require.ErrorContains(t, err, "invalid --scope")
}

func TestValidateKey(t *testing.T) {
	require.NoError(t, stash.ValidateKey("ansible/hosts.v1"))
	require.Error(t, stash.ValidateKey("has space"))
	require.Error(t, stash.ValidateKey(""))
	require.Error(t, stash.ValidateKey(strings.Repeat("k", 256)))
}

func TestRunGet(t *testing.T) {
	api := &fakeAPI{entries: map[string]types.StashEntry{
		"hosts":  {Key: "hosts", Value: ptr(`{"all":["10.0.0.1"]}`), Format: "JSON"},
		"secret": {Key: "secret", Value: ptr("shh"), Sensitive: true},
		"masked": {Key: "masked", Sensitive: true},
	}}

	var out bytes.Buffer
	require.NoError(t, stash.RunGet(t.Context(), api, instance, "hosts", "text", &out))
	require.Equal(t, `{"all":["10.0.0.1"]}`, out.String())

	out.Reset()
	require.NoError(t, stash.RunGet(t.Context(), api, instance, "secret", "text", &out))
	require.Equal(t, "shh", out.String())

	out.Reset()
	require.NoError(t, stash.RunGet(t.Context(), api, instance, "hosts", "json", &out))
	require.Contains(t, out.String(), `"key": "hosts"`)

	err := stash.RunGet(t.Context(), api, instance, "masked", "text", &out)
	require.ErrorContains(t, err, "sensitive")

	err = stash.RunGet(t.Context(), api, instance, "missing", "text", &out)
	var notSet *stash.NotSetError
	require.True(t, errors.As(err, &notSet))
	require.Equal(t, 2, notSet.ExitCode())

	err = stash.RunGet(t.Context(), api, instance, "hosts", "yaml", &out)
	require.ErrorContains(t, err, "unsupported output format")
}

func TestRunSet(t *testing.T) {
	api := &fakeAPI{}
	var out bytes.Buffer

	opts := stash.SetOptions{Format: "json", TTL: 60, Label: "Hosts", Immutable: true, Sensitive: true}
	require.NoError(t, stash.RunSet(t.Context(), api, instance, "hosts", `{"a":1}`, opts, nil, &out))
	require.Equal(t, instance, api.setScope)
	require.Equal(t, sdkstash.SetInput{Value: `{"a":1}`, Label: "Hosts", Format: sdkstash.FormatJSON, TTL: time.Minute, Immutable: true, Sensitive: true}, api.setInput)
	require.Contains(t, out.String(), "Stashed `hosts` in instance `proj-env-app`")

	require.NoError(t, stash.RunSet(t.Context(), api, instance, "hosts", "-", stash.SetOptions{}, strings.NewReader("from stdin"), &out))
	require.Equal(t, "from stdin", api.setInput.Value)
	require.Equal(t, sdkstash.FormatText, api.setInput.Format)

	cases := map[string]struct {
		key, value string
		opts       stash.SetOptions
		want       string
	}{
		"json array":   {"k", `[1]`, stash.SetOptions{Format: "json"}, "JSON object"},
		"invalid json": {"k", `{`, stash.SetOptions{Format: "json"}, "JSON object"},
		"bad format":   {"k", "v", stash.SetOptions{Format: "yaml"}, "invalid --format"},
		"negative ttl": {"k", "v", stash.SetOptions{TTL: -1}, "invalid --ttl"},
		"too large":    {"k", strings.Repeat("x", 65537), stash.SetOptions{}, "limit is 65536"},
		"bad key":      {"bad key", "v", stash.SetOptions{}, "invalid key"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := stash.RunSet(t.Context(), &fakeAPI{}, instance, tc.key, tc.value, tc.opts, nil, &out)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRunDelete(t *testing.T) {
	api := &fakeAPI{entries: map[string]types.StashEntry{"hosts": {Key: "hosts"}}}
	var out bytes.Buffer

	require.NoError(t, stash.RunDelete(t.Context(), api, instance, "hosts", &out))
	require.NotContains(t, api.entries, "hosts")
	require.Contains(t, out.String(), "Deleted `hosts`")

	out.Reset()
	require.NoError(t, stash.RunDelete(t.Context(), api, instance, "hosts", &out))
	require.Contains(t, out.String(), "is not set")

	api = &fakeAPI{entries: map[string]types.StashEntry{"hosts": {Key: "hosts"}}, deleteErr: errors.New("forbidden")}
	require.ErrorContains(t, stash.RunDelete(t.Context(), api, instance, "hosts", &out), "forbidden")
}

func TestRunList(t *testing.T) {
	api := &fakeAPI{entries: map[string]types.StashEntry{
		"a": {Key: "a", Value: ptr("one\ntwo"), Format: "TEXT", Label: "First"},
		"b": {Key: "b", Value: ptr("hidden"), Format: "TEXT", Sensitive: true, Immutable: true},
	}}

	var out bytes.Buffer
	require.NoError(t, stash.RunList(t.Context(), api, instance, "table", &out))
	require.Contains(t, out.String(), `one\ntwo`)
	require.Contains(t, out.String(), "(sensitive)")
	require.Contains(t, out.String(), "immutable,sensitive")
	require.NotContains(t, out.String(), "hidden")

	out.Reset()
	require.NoError(t, stash.RunList(t.Context(), &fakeAPI{}, instance, "json", &out))
	require.Equal(t, "[]\n", out.String())

	require.ErrorContains(t, stash.RunList(t.Context(), &fakeAPI{listErr: errors.New("boom")}, instance, "json", &out), "boom")
	require.ErrorContains(t, stash.RunList(t.Context(), api, instance, "yaml", &out), "unsupported output format")
}
