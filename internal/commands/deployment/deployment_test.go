package deployment_test

import (
	"context"
	"errors"
	"testing"

	"xo/internal/commands/deployment"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/provisioning/deployments"
	"github.com/stretchr/testify/require"
)

type fakeAPI struct {
	id     string
	status deployments.Status
	err    error
}

func (f *fakeAPI) UpdateDeploymentStatus(_ context.Context, id string, status deployments.Status) (*deployments.Deployment, error) {
	f.id, f.status = id, status
	return &deployments.Deployment{}, f.err
}

func TestRunStatus(t *testing.T) {
	api := &fakeAPI{}
	require.NoError(t, deployment.RunStatus(t.Context(), api, "dep-1", deployments.StatusCompleted))
	require.Equal(t, "dep-1", api.id)
	require.Equal(t, deployments.StatusCompleted, api.status)
}

func TestRunStatus_Error(t *testing.T) {
	api := &fakeAPI{err: errors.New("boom")}
	require.ErrorContains(t, deployment.RunStatus(t.Context(), api, "dep-1", deployments.StatusFailed), "boom")
}
