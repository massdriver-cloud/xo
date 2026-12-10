package cmd

import (
	"fmt"
	"os"

	"xo/internal/commands/stash"
	"xo/internal/telemetry"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver"
	sdkstash "github.com/massdriver-cloud/massdriver-sdk-go/massdriver/platform/stash"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

var stashCmd = &cobra.Command{
	Use:   "stash",
	Short: "Read and write the stash of the running deployment",
	Long: `Reads and writes stash entries during a deployment. Each command works on the
stash of the deployment's instance (--scope instance, the default) or of the
deployment itself (--scope deployment).

Keys use letters, digits, and _ . / -, up to 255 characters. A value can be up
to 65536 bytes. A JSON value must be an object.

Stash is an alpha API. It can change or be removed at any time.`,
}

var stashGetCmd = &cobra.Command{
	Use:   "get <key>",
	Short: "Print a stash entry's value",
	Long: `Prints the entry's value exactly as stored, with no trailing newline, so it can
be captured or piped to jq. With -o json it prints the whole entry.

Exits with code 2 when the key is not set or has expired, and 1 on any other error.`,
	Args: cobra.ExactArgs(1),
	RunE: runStashGet,
}

var stashSetCmd = &cobra.Command{
	Use:   "set <key> <value>",
	Short: "Set a stash entry's value",
	Long: `Stores the value under the key. A value of - reads it from stdin.

A set replaces the whole entry: the value, format, label, TTL, and flags all
come from the new write.`,
	Args: cobra.ExactArgs(2),
	RunE: runStashSet,
}

var stashDeleteCmd = &cobra.Command{
	Use:     "delete <key>",
	Aliases: []string{"rm"},
	Short:   "Delete a stash entry",
	Long:    `Deletes the entry under the key. Deleting a key that is not set succeeds.`,
	Args:    cobra.ExactArgs(1),
	RunE:    runStashDelete,
}

var stashListCmd = &cobra.Command{
	Use:     "list",
	Aliases: []string{"ls"},
	Short:   "List the stash entries in a scope",
	Long:    `Lists the entries in the stash. The table masks sensitive values.`,
	Args:    cobra.NoArgs,
	RunE:    runStashList,
}

func init() {
	rootCmd.AddCommand(stashCmd)
	stashCmd.PersistentFlags().String("scope", "instance", "Stash to use (instance, deployment)")

	stashCmd.AddCommand(stashGetCmd)
	stashGetCmd.Flags().StringP("output", "o", "text", "Output format (text, json)")

	stashCmd.AddCommand(stashSetCmd)
	stashSetCmd.Flags().String("label", "", "Human-readable name for the entry, up to 255 characters")
	stashSetCmd.Flags().String("format", "text", "How the value is read (text, json)")
	stashSetCmd.Flags().Int("ttl", 0, "Delete the entry this many seconds after the write")
	stashSetCmd.Flags().Bool("immutable", false, "Keep the first value; later writes fail")
	stashSetCmd.Flags().Bool("sensitive", false, "Encrypt the value")

	stashCmd.AddCommand(stashDeleteCmd)

	stashCmd.AddCommand(stashListCmd)
	stashListCmd.Flags().StringP("output", "o", "table", "Output format (table, json)")
}

// stashSetup resolves the scope and builds the client. It runs after the
// command's flags are read, so usage errors still print usage.
func stashSetup(cmd *cobra.Command) (stash.API, sdkstash.Scope, error) {
	cmd.SilenceUsage = true
	name, _ := cmd.Flags().GetString("scope")
	scope, err := stash.ResolveScope(name, stash.Env{
		InstanceID:   os.Getenv("MASSDRIVER_INSTANCE_ID"),
		DeploymentID: os.Getenv("MASSDRIVER_DEPLOYMENT_ID"),
	})
	if err != nil {
		return nil, sdkstash.Scope{}, err
	}
	mdClient, err := massdriver.NewClient(massdriver.WithDeploymentTokenAuth())
	if err != nil {
		return nil, sdkstash.Scope{}, fmt.Errorf("error initializing massdriver client: %w", err)
	}
	return mdClient.Stash, scope, nil
}

// recordError marks the span failed without logging, so stdout holds only
// the command's output.
func recordError(span trace.Span, err error) error {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}

func runStashGet(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runStashGet")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	output, _ := cmd.Flags().GetString("output")
	api, scope, err := stashSetup(cmd)
	if err != nil {
		return recordError(span, err)
	}
	return recordError(span, stash.RunGet(ctx, api, scope, args[0], output, cmd.OutOrStdout()))
}

func runStashSet(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runStashSet")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	var opts stash.SetOptions
	opts.Label, _ = cmd.Flags().GetString("label")
	opts.Format, _ = cmd.Flags().GetString("format")
	opts.TTL, _ = cmd.Flags().GetInt("ttl")
	opts.Immutable, _ = cmd.Flags().GetBool("immutable")
	opts.Sensitive, _ = cmd.Flags().GetBool("sensitive")
	api, scope, err := stashSetup(cmd)
	if err != nil {
		return recordError(span, err)
	}
	return recordError(span, stash.RunSet(ctx, api, scope, args[0], args[1], opts, cmd.InOrStdin(), cmd.OutOrStdout()))
}

func runStashDelete(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runStashDelete")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	api, scope, err := stashSetup(cmd)
	if err != nil {
		return recordError(span, err)
	}
	return recordError(span, stash.RunDelete(ctx, api, scope, args[0], cmd.OutOrStdout()))
}

func runStashList(cmd *cobra.Command, args []string) error {
	ctx, span := otel.Tracer("xo").Start(telemetry.GetContextWithTraceParentFromEnv(), "runStashList")
	telemetry.SetSpanAttributes(span)
	defer span.End()

	output, _ := cmd.Flags().GetString("output")
	api, scope, err := stashSetup(cmd)
	if err != nil {
		return recordError(span, err)
	}
	return recordError(span, stash.RunList(ctx, api, scope, output, cmd.OutOrStdout()))
}
