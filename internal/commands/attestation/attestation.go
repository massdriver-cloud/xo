// Package attestation holds the logic behind `xo attestation`.
package attestation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	attest "xo/internal/attestation"
	"xo/internal/attestation/compliance"
	"xo/internal/attestation/inventory"

	"github.com/rs/zerolog/log"
)

// API resolves subjects and pushes statements for the in-flight deployment.
type API interface {
	Subject(ctx context.Context, step string) (attest.ResourceDescriptor, error)
	Push(ctx context.Context, step string, stmt *attest.Statement) (string, error)
}

// NewAPI returns the production [API] for the deployment the provisioner
// runs, from the standard MASSDRIVER_* environment.
func NewAPI() (API, error) {
	p, err := attest.NewPublisher()
	if err != nil {
		return nil, err
	}
	return p, nil
}

// Options are what every attestation needs.
type Options struct {
	// Step is the bundle step the attestation is about.
	Step string
	// Timeout bounds talking to Massdriver.
	Timeout time.Duration
}

// InventoryOptions are the inputs of [RunInventory].
type InventoryOptions struct {
	Options
	Tool        string
	ToolVersion string
	// Input is the path of the tool's output.
	Input string
	// Objects is the path of a Helm release's live objects, and may be "".
	Objects string
	// Snapshot is the path of a `bicep snapshot`, and may be "".
	Snapshot string
	// Namespace is the Helm release namespace.
	Namespace string
}

// ComplianceOptions are the inputs of [RunCompliance].
type ComplianceOptions struct {
	Options
	// Input is the path of the scanner's report.
	Input  string
	Format string
	// Dir is the step's directory, which by the provisioner spec is a
	// subdirectory of the bundle, and for Terraform and OpenTofu is the root
	// module.
	Dir string
}

// RunInventory attests to the resources a step manages.
func RunInventory(ctx context.Context, newAPI func() (API, error), opts InventoryOptions) error {
	if opts.Step == "" {
		return errStepRequired
	}
	input, err := os.ReadFile(opts.Input)
	if err != nil {
		return fmt.Errorf("read inventory input: %w", err)
	}

	var components []inventory.Component
	switch opts.Tool {
	case "opentofu", "terraform":
		components, err = inventory.FromTerraformShow(input)
	case "helm":
		var objects []byte
		if objects, err = readOptional(opts.Objects); err != nil {
			return fmt.Errorf("read helm objects: %w", err)
		}
		components, err = inventory.FromHelmManifest(input, objects, opts.Namespace)
	case "bicep":
		var snapshot []byte
		if snapshot, err = readOptional(opts.Snapshot); err != nil {
			return fmt.Errorf("read bicep snapshot: %w", err)
		}
		components, err = inventory.FromAzureStack(input, snapshot)
	default:
		err = fmt.Errorf("unsupported tool %q: use opentofu, terraform, helm, or bicep", opts.Tool)
	}
	if err != nil {
		return err
	}

	summary := fmt.Sprintf("%d resources", len(components))
	if len(components) == 1 {
		summary = "1 resource"
	}
	bom := inventory.New(opts.Tool, opts.ToolVersion, time.Now(), components)
	publish(ctx, newAPI, opts.Options, "Inventory", summary, inventory.PredicateType, bom)
	return nil
}

// RunCompliance attests to a compliance scanner's report of a step.
func RunCompliance(ctx context.Context, newAPI func() (API, error), opts ComplianceOptions) error {
	if opts.Step == "" {
		return errStepRequired
	}
	report, err := os.ReadFile(opts.Input)
	if err != nil {
		return fmt.Errorf("read compliance report: %w", err)
	}

	var predicate compliance.Predicate
	switch opts.Format {
	case "sarif":
		predicate, err = compliance.FromSARIF(report)
	case "checkov":
		predicate, err = compliance.FromCheckovJSON(report)
	default:
		err = fmt.Errorf("unsupported format %q: use sarif or checkov", opts.Format)
	}
	if err != nil {
		return err
	}

	if err := predicate.Relocate(opts.Dir, filepath.Dir(opts.Dir)); err != nil {
		log.Warn().Err(err).Msg("Could not make compliance result paths relative to the bundle")
	}
	located, err := predicate.LocateTerraform(opts.Dir, filepath.Dir(opts.Dir))
	if err != nil {
		log.Warn().Err(err).Msg("Could not find the Terraform files of compliance results")
	} else {
		log.Debug().Msgf("found the Terraform files of %d compliance results", located)
	}

	s := predicate.Summary
	summary := fmt.Sprintf("%d passed, %d failed, %d skipped", s.Passed, s.Failed, s.Skipped)
	publish(ctx, newAPI, opts.Options, "Compliance", summary, compliance.PredicateType, predicate)
	return nil
}

var errStepRequired = errors.New("a step is required: set --step or MASSDRIVER_STEP_PATH")

func readOptional(path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	return os.ReadFile(path)
}

// publish pushes a statement about the step and logs it as kind with
// summary. Failing to reach Massdriver, or Massdriver rejecting the
// attestation, only logs a warning: a Massdriver that predates attestations
// must not fail the deployment.
func publish(ctx context.Context, newAPI func() (API, error), opts Options, kind, summary, predicateType string, predicate any) {
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	digest, err := push(ctx, newAPI, opts.Step, predicateType, predicate)
	if err != nil {
		log.Warn().Err(err).Msgf("%s attestation skipped", kind)
		return
	}
	log.Debug().Msgf("pushed attestation %s for step %s", digest, opts.Step)
	log.Info().Msgf("%s attested: %s", kind, summary)
}

func push(ctx context.Context, newAPI func() (API, error), step, predicateType string, predicate any) (string, error) {
	api, err := newAPI()
	if err != nil {
		return "", err
	}
	subject, err := api.Subject(ctx, step)
	if err != nil {
		return "", err
	}
	stmt, err := attest.NewStatement(subject, predicateType, predicate)
	if err != nil {
		return "", err
	}
	return api.Push(ctx, step, stmt)
}
