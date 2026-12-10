package cmd

import (
	"fmt"
	"os"
	"xo/internal/commands/deployment"
	"xo/internal/telemetry"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/provisioning"
	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/provisioning/deployments"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
)

var deploymentCmd = &cobra.Command{
	Use:   "deployment",
	Short: "Manage Massdriver deployment events",
	Long:  ``,
}

var deploymentStartCmd = &cobra.Command{
	Use:                   "start",
	Short:                 "Generate event notifying Massdriver the deployment has started",
	RunE:                  RunDeploymentStatus,
	SilenceUsage:          true,
	SilenceErrors:         true,
	DisableFlagsInUseLine: true,
}

var deploymentCompleteCmd = &cobra.Command{
	Use:                   "complete",
	Short:                 "Generate event notifying Massdriver the deployment has completed",
	RunE:                  RunDeploymentStatus,
	SilenceUsage:          true,
	SilenceErrors:         true,
	DisableFlagsInUseLine: true,
}

var deploymentFailCmd = &cobra.Command{
	Use:                   "fail",
	Short:                 "Generate event notifying Massdriver the deployment has failed",
	RunE:                  RunDeploymentStatus,
	SilenceUsage:          true,
	SilenceErrors:         true,
	DisableFlagsInUseLine: true,
}

func init() {
	rootCmd.AddCommand(deploymentCmd)

	deploymentCmd.AddCommand(deploymentStartCmd)
	deploymentCmd.AddCommand(deploymentCompleteCmd)
	deploymentCmd.AddCommand(deploymentFailCmd)
	deploymentCmd.PersistentFlags().StringP("id", "i", os.Getenv("MASSDRIVER_DEPLOYMENT_ID"), "Massdriver deployment ID")
}

func RunDeploymentStatus(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "RunDeploymentStatus")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	deploymentID, err := cmd.Flags().GetString("id")
	if err != nil {
		return telemetry.LogError(span, err, "unable to read id flag")
	}
	if deploymentID == "" {
		missingErr := fmt.Errorf("deployment ID not set and MASSDRIVER_DEPLOYMENT_ID environment variable is not set")
		return telemetry.LogError(span, missingErr, "an error occurred while updating deployment status")
	}

	var status deployments.Status
	switch cmd.Name() {
	case "start":
		status = deployments.StatusRunning
	case "complete":
		status = deployments.StatusCompleted
	case "fail":
		status = deployments.StatusFailed
	default:
		return fmt.Errorf("unknown deployment status: %s", cmd.Name())
	}

	provClient, err := provisioning.NewClient()
	if err != nil {
		return telemetry.LogError(span, err, "an error occurred while initializing Massdriver client")
	}
	if err := deployment.RunStatus(ctx, provClient.Deployments, deploymentID, status); err != nil {
		return telemetry.LogError(span, err, "an error occurred while reporting deployment status")
	}
	return nil
}
