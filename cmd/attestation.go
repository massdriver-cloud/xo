package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	Long: `Read the resources a step manages from the IaC tool's output and attest to them.

--input is, by tool:
  opentofu, terraform  output of 'tofu show -json' or 'terraform show -json'
  helm                 output of 'helm get manifest'
  bicep                output of 'az stack <scope> show -o json'

--source names the record the inventory was read from, such as the state
file. Only its sha256 digest goes in the attestation, never its content.`,
	RunE: runAttestationInventory,
}

var attestationComplianceCmd = &cobra.Command{
	Use:   "compliance",
	Short: "Attest to a scanner's SARIF report of a step's plan",
	Long:  `Attest to a SARIF 2.1.0 report. The report is carried as the scanner wrote it, with a summary of its results.`,
	RunE:  runAttestationCompliance,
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
	attestationInventoryCmd.Flags().String("source", "", "File the inventory was read from, recorded by digest only")
	attestationInventoryCmd.Flags().StringP("namespace", "n", "", "Namespace of Helm objects whose manifest sets none")
	_ = attestationInventoryCmd.MarkFlagRequired("tool")
	_ = attestationInventoryCmd.MarkFlagRequired("input")

	attestationCmd.AddCommand(attestationComplianceCmd)
	attestationComplianceCmd.Flags().StringP("sarif", "f", "", "SARIF 2.1.0 report")
	_ = attestationComplianceCmd.MarkFlagRequired("sarif")
}

func runAttestationInventory(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runAttestationInventory")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	tool, _ := cmd.Flags().GetString("tool")
	toolVersion, _ := cmd.Flags().GetString("tool-version")
	inputPath, _ := cmd.Flags().GetString("input")
	sourcePath, _ := cmd.Flags().GetString("source")
	namespace, _ := cmd.Flags().GetString("namespace")

	input, err := os.ReadFile(inputPath)
	if err != nil {
		return telemetry.LogError(span, err, "failed to read inventory input")
	}

	var resources []inventory.Resource
	sourceType := "application/json"
	switch tool {
	case "opentofu", "terraform":
		resources, err = inventory.FromTerraformShow(input)
	case "helm":
		resources, err = inventory.FromHelmManifest(input, namespace)
		sourceType = "application/yaml"
	case "bicep":
		resources, err = inventory.FromAzureStack(input)
	default:
		err = fmt.Errorf("unsupported tool %q: use opentofu, terraform, helm, or bicep", tool)
	}
	if err != nil {
		return telemetry.LogError(span, err, "failed to read inventory")
	}

	predicate := inventory.Predicate{Tool: tool, ToolVersion: toolVersion, Resources: resources}
	if sourcePath != "" {
		source, readErr := os.ReadFile(sourcePath)
		if readErr != nil {
			return telemetry.LogError(span, readErr, "failed to read inventory source")
		}
		predicate.Source = inventory.Source(filepath.Base(sourcePath), sourceType, source)
	}

	log.Info().Msgf("attesting to %d resources managed by %s", len(resources), tool)
	if err := attest(ctx, cmd, inventory.PredicateType, predicate); err != nil {
		return telemetry.LogError(span, err, "failed to attest to inventory")
	}
	return nil
}

func runAttestationCompliance(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runAttestationCompliance")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	sarifPath, _ := cmd.Flags().GetString("sarif")
	report, err := os.ReadFile(sarifPath)
	if err != nil {
		return telemetry.LogError(span, err, "failed to read SARIF report")
	}
	predicate, err := compliance.FromSARIF(report)
	if err != nil {
		return telemetry.LogError(span, err, "failed to read SARIF report")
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
