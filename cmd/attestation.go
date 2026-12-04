package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"xo/src/attestation"
	"xo/src/attestation/compliance"
	"xo/src/attestation/inventory"
	"xo/src/telemetry"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
)

var attestationCmd = &cobra.Command{
	Use:   "attestation",
	Short: "Create and push deployment attestations",
	Long:  `Create in-toto attestations about a step of the deployment and push them to Massdriver.`,
}

var attestationInventoryCmd = &cobra.Command{
	Use:   "inventory",
	Short: "Attest to the cloud resources a step manages",
	Long: `Read the resources a step manages from the IaC tool's output and attest to
them as a CycloneDX bill of materials.

--input is, by tool:
  opentofu, terraform  output of 'tofu show -json' or 'terraform show -json'
  helm                 output of 'helm get manifest'
  bicep                output of 'az stack <scope> create' or 'az stack <scope> show'

For helm, --objects is the release's objects as the cluster holds them, for
example the output of 'kubectl get -f <manifest> -o json', so each object is
identified by its uid.

For bicep, --snapshot is the output of 'bicep snapshot' for the template and
parameters the stack was deployed with, so each resource's configuration is
hashed.`,
	RunE: runAttestationInventory,
}

var attestationComplianceCmd = &cobra.Command{
	Use:   "compliance",
	Short: "Attest to a compliance scan of a step",
	Long: `Attest to a compliance scanner's report of a step.

--format is the report's format:
  sarif    a SARIF 2.1.0 report from any scanner (default)
  checkov  output of 'checkov -o json', which also lists passed checks;
           run Checkov without --quiet, which leaves out passed and skipped checks

--terraform-dir is the root module of a Terraform or OpenTofu step, after
'init'. Each result about a resource, by its address, is pointed at the file
and lines that declare the resource, relative to --source-root. Use it for
scanners that report plan files, which report each result in the plan.

The attestation holds a summary of the report's results and the report as
SARIF, pruned to each result's rule, kind, level, message, file, lines,
resource, suppressions, and security severity, and each rule's help link.
Every other field is left out, since fields such as code snippets can hold
values from the plan.`,
	RunE: runAttestationCompliance,
}

func init() {
	rootCmd.AddCommand(attestationCmd)
	attestationCmd.PersistentFlags().StringP("step", "s", os.Getenv("MASSDRIVER_STEP_PATH"), "Bundle step the attestation is about (defaults to MASSDRIVER_STEP_PATH)")
	attestationCmd.PersistentFlags().StringP("output", "o", "", "Write the statement to this file instead of pushing it")
	attestationCmd.PersistentFlags().Duration("timeout", 30*time.Second, "Time allowed for talking to Massdriver")

	attestationCmd.AddCommand(attestationInventoryCmd)
	attestationInventoryCmd.Flags().StringP("tool", "t", "", "IaC tool: opentofu, terraform, helm, or bicep")
	attestationInventoryCmd.Flags().String("tool-version", "", "Version of the IaC tool")
	attestationInventoryCmd.Flags().StringP("input", "i", "", "File with the tool's output")
	attestationInventoryCmd.Flags().String("objects", "", "File with the Helm release's objects as the cluster holds them")
	attestationInventoryCmd.Flags().String("snapshot", "", "File with the bicep snapshot of the stack's template and parameters")
	attestationInventoryCmd.Flags().StringP("namespace", "n", "", "Namespace of Helm objects whose manifest sets none")
	_ = attestationInventoryCmd.MarkFlagRequired("tool")
	_ = attestationInventoryCmd.MarkFlagRequired("input")

	attestationCmd.AddCommand(attestationComplianceCmd)
	attestationComplianceCmd.Flags().StringP("input", "i", "", "File with the scanner's report")
	attestationComplianceCmd.Flags().StringP("format", "f", "sarif", "Format of the report: sarif or checkov")
	attestationComplianceCmd.Flags().String("terraform-dir", "", "Root module to find each resource's declaration in")
	attestationComplianceCmd.Flags().String("source-root", "", "Directory files are given relative to (defaults to --terraform-dir)")
	_ = attestationComplianceCmd.MarkFlagRequired("input")
}

func runAttestationInventory(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runAttestationInventory")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	tool, _ := cmd.Flags().GetString("tool")
	toolVersion, _ := cmd.Flags().GetString("tool-version")
	inputPath, _ := cmd.Flags().GetString("input")
	objectsPath, _ := cmd.Flags().GetString("objects")
	snapshotPath, _ := cmd.Flags().GetString("snapshot")
	namespace, _ := cmd.Flags().GetString("namespace")

	input, err := os.ReadFile(inputPath)
	if err != nil {
		return telemetry.LogError(span, err, "failed to read inventory input")
	}

	var components []inventory.Component
	switch tool {
	case "opentofu", "terraform":
		components, err = inventory.FromTerraformShow(input)
	case "helm":
		var objects []byte
		if objectsPath != "" {
			if objects, err = os.ReadFile(objectsPath); err != nil {
				return telemetry.LogError(span, err, "failed to read helm objects")
			}
		}
		components, err = inventory.FromHelmManifest(input, objects, namespace)
	case "bicep":
		var snapshot []byte
		if snapshotPath != "" {
			if snapshot, err = os.ReadFile(snapshotPath); err != nil {
				return telemetry.LogError(span, err, "failed to read bicep snapshot")
			}
		}
		components, err = inventory.FromAzureStack(input, snapshot)
	default:
		err = fmt.Errorf("unsupported tool %q: use opentofu, terraform, helm, or bicep", tool)
	}
	if err != nil {
		return telemetry.LogError(span, err, "failed to read inventory")
	}

	bom := inventory.New(tool, toolVersion, time.Now(), components)
	log.Info().Msgf("attesting to %d resources managed by %s", len(components), tool)
	if err := attest(ctx, cmd, inventory.PredicateType, bom); err != nil {
		return telemetry.LogError(span, err, "failed to attest to inventory")
	}
	return nil
}

func runAttestationCompliance(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runAttestationCompliance")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	inputPath, _ := cmd.Flags().GetString("input")
	format, _ := cmd.Flags().GetString("format")
	report, err := os.ReadFile(inputPath)
	if err != nil {
		return telemetry.LogError(span, err, "failed to read compliance report")
	}

	var predicate compliance.Predicate
	switch format {
	case "sarif":
		predicate, err = compliance.FromSARIF(report)
	case "checkov":
		predicate, err = compliance.FromCheckovJSON(report)
	default:
		err = fmt.Errorf("unsupported format %q: use sarif or checkov", format)
	}
	if err != nil {
		return telemetry.LogError(span, err, "failed to read compliance report")
	}

	if dir, _ := cmd.Flags().GetString("terraform-dir"); dir != "" {
		root, _ := cmd.Flags().GetString("source-root")
		located, err := predicate.LocateTerraform(dir, cmp.Or(root, dir))
		if err != nil {
			log.Warn().Err(err).Msg("could not find where resources are declared")
		} else {
			log.Info().Msgf("found the declarations of the resources of %d results", located)
		}
	}

	s := predicate.Summary
	log.Info().Msgf("attesting to compliance scan: %d passed, %d failed, %d skipped", s.Passed, s.Failed, s.Skipped)
	if err := attest(ctx, cmd, compliance.PredicateType, predicate); err != nil {
		return telemetry.LogError(span, err, "failed to attest to compliance scan")
	}
	return nil
}

// attest builds a statement about the step and pushes it, or writes it to
// --output. Failing to reach Massdriver, or Massdriver rejecting the
// attestation, only logs a warning: a Massdriver that predates attestations
// must not fail the deployment.
func attest(ctx context.Context, cmd *cobra.Command, predicateType string, predicate any) error {
	step, _ := cmd.Flags().GetString("step")
	output, _ := cmd.Flags().GetString("output")
	timeout, _ := cmd.Flags().GetDuration("timeout")
	if step == "" {
		return errors.New("a step is required: set --step or MASSDRIVER_STEP_PATH")
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := publish(ctx, step, output, predicateType, predicate); err != nil {
		log.Warn().Err(err).Msgf("skipping %s attestation for step %s", predicateType, step)
	}
	return nil
}

func publish(ctx context.Context, step, output, predicateType string, predicate any) error {
	publisher, err := attestation.NewPublisher()
	if err != nil {
		return err
	}
	subject, err := publisher.Subject(ctx, step)
	if err != nil {
		return err
	}
	stmt, err := attestation.NewStatement(subject, predicateType, predicate)
	if err != nil {
		return err
	}

	if output != "" {
		if err := attestation.WriteFile(output, stmt); err != nil {
			return err
		}
		log.Info().Msgf("wrote attestation to %s", output)
		return nil
	}
	digest, err := publisher.Push(ctx, step, stmt)
	if err != nil {
		return err
	}
	log.Info().Msgf("pushed attestation %s for step %s", digest, step)
	return nil
}
