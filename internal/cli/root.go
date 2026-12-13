package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"synocli/internal/apperr"
	"synocli/internal/cmdutil"
	"synocli/internal/config"
)

// Execute is the package entry point called by cmd/synocli/main.go.
func Execute(stdin io.Reader, stdout, stderr io.Writer) error {
	root, ac := newRootCmd(stdin, stdout, stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	root.SetContext(ctx)
	return runRoot(root, ac, stderr)
}

// runRoot executes the root command and routes errors that never reached
// withSession (flag/arg validation, cobra usage) through the same output
// contract: a JSON envelope in --json mode, plain stderr otherwise.
func runRoot(root *cobra.Command, ac *appContext, stderr io.Writer) error {
	start := time.Now()
	cmd, err := root.ExecuteC()
	if err == nil {
		return nil
	}
	var handled *jsonOutputHandledError
	if errors.As(err, &handled) {
		return err
	}
	var app *apperr.Error
	if !errors.As(err, &app) {
		err = apperr.Wrap("validation_error", "invalid command or arguments", 1, err)
	}
	if !ac.opts.JSON {
		for _, arg := range os.Args[1:] {
			if arg == "--" {
				break
			}
			switch arg {
			case "--json", "--json=true":
				ac.opts.JSON = true
			case "--json=false":
				ac.opts.JSON = false
			}
		}
	}
	if ac.opts.JSON {
		name := strings.TrimSpace(strings.TrimPrefix(cmd.CommandPath(), root.Name()))
		return ac.outputError(name, "", start, toAppError(err))
	}
	cmdutil.PrintError(stderr, err)
	return err
}

func newRootCmd(stdin io.Reader, stdout, stderr io.Writer) (*cobra.Command, *appContext) {
	ac := &appContext{stdin: stdin, out: stdout, err: stderr}
	defaultConfigPath, _ := config.DefaultConfigPath()
	ac.opts.ConfigPath = defaultConfigPath
	cmd := &cobra.Command{
		Use:           "synocli",
		Short:         "Synology DSM CLI",
		Version:       versionValue(),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			ac.watchJSON, _ = cmd.Flags().GetBool("watch")
			if ac.opts.Timeout <= 0 {
				return apperr.New("validation_error", "--timeout must be positive", 1)
			}
			allowed := map[string][]string{"file-type": {"all", "file", "dir"}, "format": {"zip", "7z"}, "sort-direction": {"asc", "desc"}}
			switch cmd.Name() {
			case "compress":
				allowed["mode"] = []string{"add", "store"}
			case "download":
				allowed["mode"] = []string{"download", "open"}
			}
			for name, values := range allowed {
				if cmd.Flags().Changed(name) && !slices.Contains(values, cmd.Flags().Lookup(name).Value.String()) {
					return apperr.New("validation_error", "--"+name+" must be one of "+strings.Join(values, ", "), 1)
				}
			}
			ac.maybeNotifyUpdate(cmd)
			if cmd.Flags().Lookup("password") != nil && cmd.Flags().Lookup("password").Changed && cmdutil.IsTerminal(stderr) {
				_, _ = io.WriteString(stderr, "warning: --password exposes the password to other local users via the process list; prefer --password-stdin or --credentials-file\n")
			}
			return nil
		},
	}
	cmd.SetVersionTemplate("{{.Version}}\n")
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	f := cmd.PersistentFlags()
	f.StringVar(&ac.opts.Endpoint, "endpoint", "", "Synology DSM endpoint (https://host:5001)")
	f.StringVar(&ac.opts.ConfigPath, "config", ac.opts.ConfigPath, "Path to per-user synocli config file")
	f.StringVar(&ac.opts.User, "user", "", "Synology username")
	f.StringVar(&ac.opts.Password, "password", "", "Synology password")
	f.BoolVar(&ac.opts.PasswordStdin, "password-stdin", false, "Read password from stdin")
	f.StringVar(&ac.opts.CredentialsFile, "credentials-file", "", "Path to credentials file (user=..., password=...)")
	f.BoolVar(&ac.opts.InsecureTLS, "insecure-tls", false, "Allow insecure TLS (self-signed certs)")
	f.DurationVar(&ac.opts.Timeout, "timeout", 30*time.Second, "Request timeout")
	f.BoolVar(&ac.opts.JSON, "json", false, "JSON output")
	f.BoolVar(&ac.opts.NoUpdateCheck, "no-update-check", false, "Skip background update check for this invocation")
	f.BoolVar(&ac.opts.Debug, "debug", false, "Debug request flow")

	cmd.AddCommand(newAuthCmd(ac), newDSCmd(ac), newFSCmd(ac), newInfoCmd(ac), newCLIConfigCmd(ac), newCLIUpdateCmd(ac), newVersionCmd(ac))
	validateGroups(cmd)
	return cmd, ac
}

func validateGroups(cmd *cobra.Command) {
	if cmd.HasSubCommands() && !cmd.Runnable() {
		cmd.Args = cobra.NoArgs
		cmd.RunE = func(cmd *cobra.Command, args []string) error { return cmd.Help() }
	}
	for _, sub := range cmd.Commands() {
		validateGroups(sub)
	}
}
