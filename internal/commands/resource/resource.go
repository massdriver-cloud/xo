// Package resource implements the xo resource commands.
package resource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"xo/internal/bundle"
	"xo/internal/resource"

	"github.com/rs/zerolog/log"
)

const (
	// BundleDir is where the provisioner finds the deployment's bundle.
	BundleDir = "/massdriver/bundle"
	// DefaultNameFormat is the default name of a provisioned resource.
	DefaultNameFormat = resource.DefaultNameFormat
)

// API is the SDK surface the resource commands use.
type API = resource.ResourceService

// PublishOptions are the inputs to [RunPublish].
type PublishOptions struct {
	InstanceID string
	// File is the JSON resource to publish, or "-" for stdin.
	File  string
	Field string
	Name  string
}

// RunPublish publishes the resource in opts.File.
func RunPublish(ctx context.Context, api API, opts PublishOptions) error {
	data, err := readFile(opts.File)
	if err != nil {
		return fmt.Errorf("unable to read resource file: %w", err)
	}
	resourceMap := map[string]any{}
	if err := json.Unmarshal(data, &resourceMap); err != nil {
		return fmt.Errorf("unable to unmarshal resource bytes: %w", err)
	}

	log.Info().Msg("Publishing resource...")
	if err := resource.Publish(ctx, api, resourceMap, opts.Field, opts.Name); err != nil {
		return err
	}
	log.Info().Msgf("Resource \"%s.%s\" published", opts.InstanceID, opts.Field)
	return nil
}

// DeleteOptions are the inputs to [RunDelete].
type DeleteOptions struct {
	InstanceID string
	// ID is the resource to delete. When empty it is the instance's resource
	// for Field.
	ID    string
	Field string
}

// RunDelete deletes a resource.
func RunDelete(ctx context.Context, api API, opts DeleteOptions) error {
	id := opts.ID
	if id == "" {
		instanceID := opts.InstanceID
		// TODO: This can be removed once self-hosted users are updated
		if instanceID == "" {
			packageName := os.Getenv("MASSDRIVER_PACKAGE_NAME")
			if packageName == "" {
				return errors.New("id field not set and both MASSDRIVER_INSTANCE_ID and MASSDRIVER_PACKAGE_NAME environment variables are not set")
			}
			instanceID = packageName[:strings.LastIndex(packageName, "-")]
		}
		id = instanceID + "." + opts.Field
	}

	log.Info().Msg("Deleting resource...")
	if err := resource.Delete(ctx, api, id); err != nil {
		return err
	}
	log.Info().Msgf("Resource \"%s\" deleted", id)
	return nil
}

// StepOptions name the bundle step a provision or decommission is for.
type StepOptions struct {
	InstanceID string
	StepPath   string
	// BundleDir holds massdriver.yaml and the step directories.
	BundleDir string
}

// ProvisionOptions are the inputs to [RunProvision].
type ProvisionOptions struct {
	StepOptions
	// Outputs is the provisioner's JSON outputs, or "-" for stdin.
	Outputs     string
	NameFormat  string
	Params      string
	Connections string
	Envs        string
	Secrets     string
}

// RunProvision publishes the step's resources and deletes stale ones.
func RunProvision(ctx context.Context, api API, opts ProvisionOptions) error {
	bun, templateDir, err := resolveStep(opts.StepOptions)
	if err != nil {
		return err
	}
	log.Info().Msgf(`Provisioning resources for instance "%s"...`, opts.InstanceID)

	inputs := map[string]any{}
	for _, in := range []struct{ key, path string }{
		{"params", opts.Params}, {"connections", opts.Connections}, {"envs", opts.Envs}, {"secrets", opts.Secrets},
	} {
		if inputs[in.key], err = readJSONObject(in.path); err != nil {
			return fmt.Errorf("unable to read %s: %w", in.key, err)
		}
	}
	if inputs["outputs"], err = readJSON(opts.Outputs); err != nil {
		return fmt.Errorf("unable to read outputs: %w", err)
	}

	result, err := resource.Provision(ctx, api, resource.ProvisionInput{
		InstanceID:  opts.InstanceID,
		Bundle:      bun,
		StepPath:    opts.StepPath,
		TemplateDir: templateDir,
		Inputs:      inputs,
		NameFormat:  opts.NameFormat,
	})
	if err != nil {
		return err
	}
	log.Info().Msgf("Resource provision complete: %d published, %d deleted", len(result.Published), len(result.Deleted))
	return nil
}

// RunDecommission deletes the step's resources.
func RunDecommission(ctx context.Context, api API, opts StepOptions) error {
	bun, templateDir, err := resolveStep(opts)
	if err != nil {
		return err
	}
	log.Info().Msgf(`Decommissioning resources for instance "%s"...`, opts.InstanceID)

	result, err := resource.Decommission(ctx, api, resource.DecommissionInput{
		InstanceID:  opts.InstanceID,
		Bundle:      bun,
		StepPath:    opts.StepPath,
		TemplateDir: templateDir,
	})
	if err != nil {
		return err
	}
	log.Info().Msgf("Resource decommission complete: %d deleted", len(result.Deleted))
	return nil
}

// resolveStep parses massdriver.yaml and returns the bundle and the step's
// directory, where its jq template files live.
func resolveStep(opts StepOptions) (bundle.Bundle, string, error) {
	if opts.StepPath == "" {
		return bundle.Bundle{}, "", errors.New("MASSDRIVER_STEP_PATH is not set")
	}
	bun, err := bundle.ParseBundle(filepath.Join(opts.BundleDir, "massdriver.yaml"))
	if err != nil {
		return bundle.Bundle{}, "", fmt.Errorf("unable to parse massdriver.yaml: %w", err)
	}
	return bun, filepath.Join(opts.BundleDir, opts.StepPath), nil
}

func readFile(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

// readJSON reads any JSON value from path ('-' for stdin). Outputs use this
// because their shape is dynamic.
func readJSON(path string) (any, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	return v, nil
}

// readJSONObject reads a JSON object from path. The platform-provided inputs
// (params, connections, envs, secrets) are always objects.
func readJSONObject(path string) (map[string]any, error) {
	v, err := readJSON(path)
	if err != nil {
		return nil, err
	}
	if v == nil {
		// null was previously accepted as an empty object; keep that behavior.
		return map[string]any{}, nil
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must contain a JSON object", path)
	}
	return obj, nil
}
