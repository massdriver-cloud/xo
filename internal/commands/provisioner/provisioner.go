// Package provisioner implements the xo provisioner commands.
package provisioner

import (
	"context"
	"fmt"

	"xo/internal/massdriver"
	tf "xo/internal/provisioners/terraform"

	"github.com/rs/zerolog/log"
)

// RunTerraformBackendHTTP writes a Terraform HTTP backend config for step to
// output, unless the step already configures a backend.
func RunTerraformBackendHTTP(ctx context.Context, output, step string) error {
	spec, err := massdriver.GetSpecification()
	if err != nil {
		return fmt.Errorf("read Massdriver specification: %w", err)
	}
	log.Info().Msg("Checking for an existing terraform backend configuration...")
	return tf.GenerateBackendHTTPFile(ctx, output, spec, step)
}
