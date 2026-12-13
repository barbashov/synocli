package cli

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"synocli/internal/config"
)

func (a *appContext) resolveRuntimeOptions(cmd *cobra.Command) (config.GlobalOptions, error) {
	out := a.opts
	passwordFlag := cmd.Root().PersistentFlags().Lookup("password")
	if passwordFlag == nil {
		passwordFlag = cmd.Flags().Lookup("password")
	}
	configPath := strings.TrimSpace(out.ConfigPath)
	if configPath == "" {
		var err error
		configPath, err = config.DefaultConfigPath()
		if err != nil {
			return config.GlobalOptions{}, err
		}
	}
	out.ConfigPath = configPath
	fileCfg, err := config.LoadConfigFile(configPath, cmd.Flags().Lookup("config").Changed)
	if err != nil {
		return config.GlobalOptions{}, err
	}

	if cmd.Flags().Changed("endpoint") {
		saved, err1 := config.ValidateEndpoint(fileCfg.Endpoint)
		target, err2 := config.ValidateEndpoint(out.Endpoint)
		if err1 != nil || err2 != nil || saved.String() != target.String() {
			fileCfg.User, fileCfg.Password, fileCfg.InsecureTLS, fileCfg.ReuseSession = "", "", false, false
			if err2 == nil && out.CredentialsFile == "" && (!cmd.Flags().Changed("user") || (!passwordFlag.Changed && !out.PasswordStdin)) {
				return config.GlobalOptions{}, errors.New("a different endpoint requires explicit credentials")
			}
		}
	}
	if cmd.Flags().Changed("user") && out.User != fileCfg.User {
		fileCfg.Password = ""
	}
	if !cmd.Flags().Lookup("endpoint").Changed && strings.TrimSpace(fileCfg.Endpoint) != "" {
		out.Endpoint = fileCfg.Endpoint
	}
	if !cmd.Flags().Lookup("user").Changed && strings.TrimSpace(fileCfg.User) != "" {
		out.User = fileCfg.User
	}
	// An explicit --password-stdin outranks the config-file password; merging
	// the file value here would trip the mutual-exclusion check below.
	if !passwordFlag.Changed && !out.PasswordStdin && strings.TrimSpace(fileCfg.Password) != "" {
		out.Password = fileCfg.Password
	}
	if !cmd.Flags().Lookup("insecure-tls").Changed {
		out.InsecureTLS = fileCfg.InsecureTLS
	}
	if !cmd.Flags().Lookup("timeout").Changed && fileCfg.Timeout > 0 {
		out.Timeout = fileCfg.Timeout
	}
	out.ReuseSession = fileCfg.ReuseSession

	if out.CredentialsFile != "" {
		if cmd.Flags().Lookup("user").Changed || passwordFlag.Changed || out.PasswordStdin {
			return config.GlobalOptions{}, errors.New("use --credentials-file without --user, --password, or --password-stdin")
		}
		// The credentials file is authoritative; load it now (rather than only at
		// login time) so identity output (whoami/ping) is correct even when a
		// cached session skips the login that would otherwise populate User.
		out.User = ""
		out.Password = ""
		if err := out.LoadCredentialsFile(); err != nil {
			return config.GlobalOptions{}, err
		}
	}
	if out.Password != "" && out.PasswordStdin {
		return config.GlobalOptions{}, errors.New("use only one of --password or --password-stdin")
	}
	return out, nil
}
