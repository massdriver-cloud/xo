// Package stash holds the logic behind `xo stash`.
package stash

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/gql"
	sdkstash "github.com/massdriver-cloud/massdriver-sdk-go/massdriver/platform/stash"
	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/platform/types"
)

// API is the narrow SDK surface the stash commands use.
type API interface {
	Get(ctx context.Context, scope sdkstash.Scope, key string) (*types.StashEntry, error)
	Iter(ctx context.Context, scope sdkstash.Scope, input sdkstash.ListInput) iter.Seq2[types.StashEntry, error]
	Set(ctx context.Context, scope sdkstash.Scope, key string, input sdkstash.SetInput) (*types.StashEntry, error)
	Delete(ctx context.Context, scope sdkstash.Scope, key string) error
}

const (
	maxKeyLength   = 255
	maxValueLength = 65536
)

var keyPattern = regexp.MustCompile(`^[a-zA-Z0-9_./-]+$`)

// NotSetError reports a key that has no entry, or whose entry has expired.
// The command exits with code 2, so a script can tell it apart from a failure.
type NotSetError struct {
	Key   string
	Scope sdkstash.Scope
}

func (e *NotSetError) Error() string {
	return fmt.Sprintf("%s is not set in %s %s", e.Key, e.Scope.Kind, e.Scope.ID)
}

// ExitCode is the process exit code for a key that is not set.
func (e *NotSetError) ExitCode() int { return 2 }

// Env holds the deployment's identifiers that the scopes resolve to.
type Env struct {
	InstanceID   string
	DeploymentID string
}

// ResolveScope returns the stash of the running deployment's instance or of
// the deployment itself.
func ResolveScope(name string, env Env) (sdkstash.Scope, error) {
	switch name {
	case "", "instance":
		if env.InstanceID == "" {
			return sdkstash.Scope{}, errors.New("--scope instance needs MASSDRIVER_INSTANCE_ID, which is not set")
		}
		return sdkstash.Scope{Kind: sdkstash.ScopeInstance, ID: env.InstanceID}, nil
	case "deployment":
		if env.DeploymentID == "" {
			return sdkstash.Scope{}, errors.New("--scope deployment needs MASSDRIVER_DEPLOYMENT_ID, which is not set")
		}
		return sdkstash.Scope{Kind: sdkstash.ScopeDeployment, ID: env.DeploymentID}, nil
	}
	return sdkstash.Scope{}, fmt.Errorf("invalid --scope %q: use instance or deployment", name)
}

// ValidateKey checks a key against the stash's key rules.
func ValidateKey(key string) error {
	if len(key) > maxKeyLength || !keyPattern.MatchString(key) {
		return fmt.Errorf("invalid key %q: use letters, digits, and _ . / -, up to %d characters", key, maxKeyLength)
	}
	return nil
}

// RunGet prints an entry's value exactly as stored. With output "json" it
// prints the whole entry. A key that is not set returns a [*NotSetError].
func RunGet(ctx context.Context, api API, scope sdkstash.Scope, key, output string, out io.Writer) error {
	if output != "text" && output != "json" {
		return fmt.Errorf("unsupported output format: %s", output)
	}
	if err := ValidateKey(key); err != nil {
		return err
	}
	entry, err := api.Get(ctx, scope, key)
	if errors.Is(err, gql.ErrNotFound) {
		return &NotSetError{Key: key, Scope: scope}
	}
	if err != nil {
		return err
	}

	if output == "json" {
		return writeJSON(out, entry)
	}
	if entry.Value == nil {
		return fmt.Errorf("%s in %s %s is sensitive and its value was not returned", key, scope.Kind, scope.ID)
	}
	_, err = io.WriteString(out, *entry.Value)
	return err
}

// SetOptions holds the flags of `xo stash set`.
type SetOptions struct {
	Label     string
	Format    string
	TTL       int
	Immutable bool
	Sensitive bool
}

// RunSet stores value under key. A value of "-" reads it from in.
func RunSet(ctx context.Context, api API, scope sdkstash.Scope, key, value string, opts SetOptions, in io.Reader, out io.Writer) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	input := sdkstash.SetInput{Label: opts.Label, Immutable: opts.Immutable, Sensitive: opts.Sensitive}

	switch strings.ToLower(opts.Format) {
	case "", "text":
		input.Format = sdkstash.FormatText
	case "json":
		input.Format = sdkstash.FormatJSON
	default:
		return fmt.Errorf("invalid --format %q: use text or json", opts.Format)
	}
	if opts.TTL < 0 {
		return fmt.Errorf("invalid --ttl %d: use zero or more seconds", opts.TTL)
	}
	input.TTL = time.Duration(opts.TTL) * time.Second

	if value == "-" {
		data, err := io.ReadAll(in)
		if err != nil {
			return fmt.Errorf("read value from stdin: %w", err)
		}
		value = string(data)
	}
	if len(value) > maxValueLength {
		return fmt.Errorf("value is %d bytes: the limit is %d", len(value), maxValueLength)
	}
	if input.Format == sdkstash.FormatJSON {
		var obj map[string]any
		if err := json.Unmarshal([]byte(value), &obj); err != nil || obj == nil {
			return errors.New("--format json needs the value to be a JSON object")
		}
	}
	input.Value = value

	if _, err := api.Set(ctx, scope, key, input); err != nil {
		return err
	}
	_, err := fmt.Fprintf(out, "✅ Stashed `%s` in %s `%s`\n", key, scope.Kind, scope.ID)
	return err
}

// RunDelete deletes the entry under key. A key that is not set is not an error.
func RunDelete(ctx context.Context, api API, scope sdkstash.Scope, key string, out io.Writer) error {
	if err := ValidateKey(key); err != nil {
		return err
	}
	if err := api.Delete(ctx, scope, key); err != nil {
		if _, getErr := api.Get(ctx, scope, key); errors.Is(getErr, gql.ErrNotFound) {
			_, err := fmt.Fprintf(out, "`%s` is not set in %s `%s`\n", key, scope.Kind, scope.ID)
			return err
		}
		return err
	}
	_, err := fmt.Fprintf(out, "Deleted `%s` from %s `%s`\n", key, scope.Kind, scope.ID)
	return err
}

const timeFormat = "2006-01-02 15:04:05"

// RunList lists the entries in scope.
func RunList(ctx context.Context, api API, scope sdkstash.Scope, output string, out io.Writer) error {
	if output != "table" && output != "json" {
		return fmt.Errorf("unsupported output format: %s", output)
	}
	entries, err := types.Collect(api.Iter(ctx, scope, sdkstash.ListInput{}))
	if err != nil {
		return err
	}

	if output == "json" {
		if entries == nil {
			entries = []types.StashEntry{}
		}
		return writeJSON(out, entries)
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "KEY\tLABEL\tVALUE\tFORMAT\tFLAGS\tEXPIRES\tUPDATED")
	for _, e := range entries {
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", e.Key, truncate(e.Label, 40), valueCell(e), e.Format, flagsCell(e), formatTime(e.ExpiresAt), formatTime(e.UpdatedAt))
	}
	return w.Flush()
}

func valueCell(e types.StashEntry) string {
	if e.Value == nil || e.Sensitive {
		return "(sensitive)"
	}
	return truncate(strings.ReplaceAll(*e.Value, "\n", `\n`), 60)
}

func flagsCell(e types.StashEntry) string {
	var flags []string
	if e.Immutable {
		flags = append(flags, "immutable")
	}
	if e.Sensitive {
		flags = append(flags, "sensitive")
	}
	return strings.Join(flags, ",")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-3]) + "..."
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeFormat)
}

func writeJSON(out io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal to JSON: %w", err)
	}
	_, err = fmt.Fprintln(out, string(data))
	return err
}
