package cmd

import (
	"xo/internal/commands/resource"
	"xo/internal/telemetry"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/provisioning"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
)

var resourceCmd = &cobra.Command{
	Use:     "resource",
	Short:   "Resource tools",
	Long:    ``,
	Aliases: []string{"artifact"},
}

var resourcePublishCmd = &cobra.Command{
	Use:   "publish",
	Short: "Publishes a resource during provisioning",
	RunE:  runResourcePublish,
}

var resourceDeleteCmd = &cobra.Command{
	Use:   "delete",
	Short: "Deletes a resource during decommission",
	RunE:  runResourceDelete,
}

var resourceProvisionCmd = &cobra.Command{
	Use:   "provision",
	Short: "Publishes the current step's resources and removes stale ones",
	Long: `Renders and publishes a resource for every jq template in the current step, then
deletes any resource on the instance whose field is no longer declared in massdriver.yaml
(e.g. after a bundle update removed or renamed it).

Templates are evaluated against {params, connections, envs, secrets, outputs}, where
outputs is whatever JSON the provisioner produced (an object of IaC outputs for
OpenTofu/Terraform, an array of rendered manifests for Helm). Templates are looked up,
in priority order, from:
  1. steps[].resources.<field>.template in massdriver.yaml
  2. resource_<field>.jq in the step directory
  3. artifact_<field>.jq in the step directory (legacy)`,
	RunE: runResourceProvision,
}

var resourceDecommissionCmd = &cobra.Command{
	Use:   "decommission",
	Short: "Deletes the current step's resources",
	Long: `Deletes the resources this step manages (those it has an inline or file template
for) plus any resource whose field is no longer declared in massdriver.yaml. Resources
managed by other steps are left for those steps. Run it only after the step's
decommission has succeeded.`,
	RunE: runResourceDecommission,
}

func init() {
	rootCmd.AddCommand(resourceCmd)

	resourceCmd.AddCommand(resourcePublishCmd)
	resourcePublishCmd.Flags().StringP("file", "f", "", "Path to the json formatted resource file to send (use '-' for stdin)")
	resourcePublishCmd.Flags().StringP("field", "d", "", "Resource field in the massdriver.yaml file")
	resourcePublishCmd.Flags().StringP("name", "n", "", "Human friendly name of the resource")
	resourcePublishCmd.MarkFlagRequired("file")
	resourcePublishCmd.MarkFlagRequired("field")
	resourcePublishCmd.MarkFlagRequired("name")

	resourceCmd.AddCommand(resourceDeleteCmd)
	resourceDeleteCmd.Flags().StringP("field", "d", "", "Resource field in the massdriver.yaml file")
	resourceDeleteCmd.Flags().StringP("id", "i", "", "Resource identifier")
	resourceDeleteCmd.MarkFlagRequired("field")

	resourceCmd.AddCommand(resourceProvisionCmd)
	resourceProvisionCmd.Flags().StringP("outputs", "o", "", "Path to the json formatted provisioner outputs (use '-' for stdin)")
	resourceProvisionCmd.Flags().StringP("name", "n", resource.DefaultNameFormat, "Human friendly resource name ({field} and {instance} are substituted)")
	resourceProvisionCmd.Flags().String("params", "/massdriver/params.json", "Path to params json")
	resourceProvisionCmd.Flags().String("connections", "/massdriver/connections.json", "Path to connections json")
	resourceProvisionCmd.Flags().String("envs", "/massdriver/envs.json", "Path to envs json")
	resourceProvisionCmd.Flags().String("secrets", "/massdriver/secrets.json", "Path to secrets json")
	resourceProvisionCmd.MarkFlagRequired("outputs")

	resourceCmd.AddCommand(resourceDecommissionCmd)
}

func runResourcePublish(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runResourcePublish")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	var opts resource.PublishOptions
	var err error
	if opts.File, err = cmd.Flags().GetString("file"); err != nil {
		return telemetry.LogError(span, err, "unable to read file flag")
	}
	if opts.Field, err = cmd.Flags().GetString("field"); err != nil {
		return telemetry.LogError(span, err, "unable to read field flag")
	}
	if opts.Name, err = cmd.Flags().GetString("name"); err != nil {
		return telemetry.LogError(span, err, "unable to read name flag")
	}
	cmd.SilenceUsage = true

	provClient, err := provisioning.NewClient()
	if err != nil {
		return telemetry.LogError(span, err, "an error occurred while initializing Massdriver client")
	}
	opts.InstanceID = provClient.Config().InstanceID

	if err := resource.RunPublish(ctx, provClient.Resources, opts); err != nil {
		return telemetry.LogError(span, err, "an error occurred while publishing resource")
	}
	return nil
}

func runResourceDelete(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runResourceDelete")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	var opts resource.DeleteOptions
	var err error
	if opts.ID, err = cmd.Flags().GetString("id"); err != nil {
		return telemetry.LogError(span, err, "unable to read id flag")
	}
	if opts.Field, err = cmd.Flags().GetString("field"); err != nil {
		return telemetry.LogError(span, err, "unable to read field flag")
	}
	cmd.SilenceUsage = true

	provClient, err := provisioning.NewClient()
	if err != nil {
		return telemetry.LogError(span, err, "an error occurred while initializing Massdriver client")
	}
	opts.InstanceID = provClient.Config().InstanceID

	if err := resource.RunDelete(ctx, provClient.Resources, opts); err != nil {
		return telemetry.LogError(span, err, "an error occurred while deleting resource")
	}
	return nil
}

func runResourceProvision(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runResourceProvision")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	var opts resource.ProvisionOptions
	var err error
	if opts.Outputs, err = cmd.Flags().GetString("outputs"); err != nil {
		return telemetry.LogError(span, err, "unable to read outputs flag")
	}
	if opts.NameFormat, err = cmd.Flags().GetString("name"); err != nil {
		return telemetry.LogError(span, err, "unable to read name flag")
	}
	opts.Params, _ = cmd.Flags().GetString("params")
	opts.Connections, _ = cmd.Flags().GetString("connections")
	opts.Envs, _ = cmd.Flags().GetString("envs")
	opts.Secrets, _ = cmd.Flags().GetString("secrets")
	cmd.SilenceUsage = true

	provClient, err := provisioning.NewClient()
	if err != nil {
		return telemetry.LogError(span, err, "an error occurred while initializing Massdriver client")
	}
	opts.StepOptions = stepOptions(provClient.Config())

	if err := resource.RunProvision(ctx, provClient.Resources, opts); err != nil {
		return telemetry.LogError(span, err, "an error occurred while provisioning resources")
	}
	return nil
}

func runResourceDecommission(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runResourceDecommission")
	telemetry.SetSpanAttributes(span)
	defer span.End()
	cmd.SilenceUsage = true

	provClient, err := provisioning.NewClient()
	if err != nil {
		return telemetry.LogError(span, err, "an error occurred while initializing Massdriver client")
	}

	if err := resource.RunDecommission(ctx, provClient.Resources, stepOptions(provClient.Config())); err != nil {
		return telemetry.LogError(span, err, "an error occurred while decommissioning resources")
	}
	return nil
}

func stepOptions(c provisioning.Config) resource.StepOptions {
	return resource.StepOptions{InstanceID: c.InstanceID, StepPath: c.StepPath, BundleDir: resource.BundleDir}
}
