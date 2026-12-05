package cmd

import (
	"os"
	"time"

	"xo/src/commands/attestation"
	"xo/src/telemetry"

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

Each resource's bom-ref is its cloud ID. For opentofu and terraform, xo reads
it only from providers it knows the cloud ID attribute of, such as an AWS
resource's arn, and leaves it out for other resources.

For helm, --objects is the release's objects as the cluster holds them, for
example the output of 'kubectl get -f <manifest> -o json', so objects that are
cluster-scoped aren't given the release namespace.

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

	opts := attestation.InventoryOptions{Options: attestationOptions(cmd)}
	opts.Tool, _ = cmd.Flags().GetString("tool")
	opts.ToolVersion, _ = cmd.Flags().GetString("tool-version")
	opts.Input, _ = cmd.Flags().GetString("input")
	opts.Objects, _ = cmd.Flags().GetString("objects")
	opts.Snapshot, _ = cmd.Flags().GetString("snapshot")
	opts.Namespace, _ = cmd.Flags().GetString("namespace")

	if err := attestation.RunInventory(ctx, attestation.NewAPI, opts); err != nil {
		return telemetry.LogError(span, err, "failed to attest to inventory")
	}
	return nil
}

func runAttestationCompliance(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runAttestationCompliance")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	opts := attestation.ComplianceOptions{Options: attestationOptions(cmd)}
	opts.Input, _ = cmd.Flags().GetString("input")
	opts.Format, _ = cmd.Flags().GetString("format")
	opts.TerraformDir, _ = cmd.Flags().GetString("terraform-dir")
	opts.SourceRoot, _ = cmd.Flags().GetString("source-root")

	if err := attestation.RunCompliance(ctx, attestation.NewAPI, opts); err != nil {
		return telemetry.LogError(span, err, "failed to attest to compliance scan")
	}
	return nil
}

func attestationOptions(cmd *cobra.Command) attestation.Options {
	var opts attestation.Options
	opts.Step, _ = cmd.Flags().GetString("step")
	opts.Timeout, _ = cmd.Flags().GetDuration("timeout")
	return opts
}
