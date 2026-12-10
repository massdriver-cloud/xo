// Package bundle implements the xo bundle commands.
package bundle

import (
	"context"
	"fmt"

	"xo/internal/bundle"

	"github.com/rs/zerolog/log"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/content/file"
)

// API is the SDK surface the bundle commands use.
type API interface {
	Target(repoName string) (oras.Target, error)
}

// PullOptions are the inputs to [RunPull].
type PullOptions struct {
	Name    string
	Version string
	// Dir is where the bundle's files are written.
	Dir string
}

// RunPull pulls a bundle version from Massdriver into opts.Dir.
func RunPull(ctx context.Context, api API, opts PullOptions) error {
	repo, err := api.Target(opts.Name)
	if err != nil {
		return fmt.Errorf("get bundle repository: %w", err)
	}
	store, err := file.New(opts.Dir)
	if err != nil {
		return fmt.Errorf("create file store: %w", err)
	}
	defer store.Close()

	log.Info().Msgf("pulling bundle %s:%s...", opts.Name, opts.Version)
	desc, err := bundle.Pull(ctx, repo, store, opts.Version)
	if err != nil {
		return err
	}
	log.Info().Msg("bundle pulled")
	log.Debug().Msg("bundle digest: " + desc.Digest.String())
	return nil
}
