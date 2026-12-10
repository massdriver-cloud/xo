// Package deployment implements the xo deployment commands.
package deployment

import (
	"context"

	"xo/internal/deployment"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/provisioning/deployments"
	"github.com/rs/zerolog/log"
)

// API is the SDK surface the deployment commands use.
type API = deployment.DeploymentService

// RunStatus reports the deployment's status to Massdriver.
func RunStatus(ctx context.Context, api API, id string, status deployments.Status) error {
	log.Info().Msgf("sending deployment status: %s", status)
	if err := deployment.UpdateDeploymentStatus(ctx, api, id, status); err != nil {
		return err
	}
	log.Info().Msgf("deployment status event sent: %s", status)
	return nil
}
