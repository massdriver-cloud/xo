package cmd

import (
	"fmt"
	"xo/internal/commands/bundle"
	"xo/internal/telemetry"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.opentelemetry.io/otel"
)

var bundleCmd = &cobra.Command{
	Use:   "bundle",
	Short: "Bundle development tools",
	Long:  ``,
}

var bundlePullCmd = &cobra.Command{
	Use:   "pull",
	Short: "Pulls a bundle from Massdriver",
	RunE:  runBundlePull,
}

func init() {
	rootCmd.AddCommand(bundleCmd)

	bundleCmd.AddCommand(bundlePullCmd)
	bundlePullCmd.Flags().StringP("version", "v", "", "Bundle version")
	bundlePullCmd.Flags().StringP("name", "n", "", "Bundle name")
	viper.BindPFlag("bundle.version", bundlePullCmd.Flags().Lookup("version"))
	viper.BindPFlag("bundle.name", bundlePullCmd.Flags().Lookup("name"))
}

func runBundlePull(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runBundlePull")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	bundleName := viper.GetString("bundle.name")
	if bundleName == "" {
		return telemetry.LogError(span, fmt.Errorf("required flag bundleName must be set via flag or environment variable"), "an error occurred while pulling bundle")
	}
	bundleVersion := viper.GetString("bundle.version")
	if bundleVersion == "" {
		return telemetry.LogError(span, fmt.Errorf("required flag bundleVersion must be set via flag or environment variable"), "an error occurred while pulling bundle")
	}

	// xo runs inside a provisioner container, so it needs to authenticate with the deployment token
	mdClient, err := massdriver.NewClient(massdriver.WithDeploymentTokenAuth())
	if err != nil {
		return fmt.Errorf("error initializing massdriver client: %w", err)
	}

	opts := bundle.PullOptions{
		Name:    bundleName,
		Version: bundleVersion,
		Dir:     "bundle",
	}
	if err := bundle.RunPull(ctx, mdClient.OciRepos, opts); err != nil {
		return telemetry.LogError(span, err, "an error occurred while pulling bundle")
	}
	return nil
}
