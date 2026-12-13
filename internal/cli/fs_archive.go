package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"synocli/internal/apperr"
	"synocli/internal/synology/filestation"
)

func newFSExtractCmd(ac *appContext) *cobra.Command {
	var dest string
	var overwrite bool
	var keepDir bool
	var createSubfolder bool
	var password string
	cmd := newTaskStartCmd(ac, filestation.APIExtract, "extract", "Extract archive", "start", cobra.ExactArgs(1), func(args []string) (map[string]string, error) {
		return map[string]string{
			"file_path":        cleanFolderPath(args[0]),
			"dest_folder_path": cleanFolderPath(dest),
			"overwrite":        fmt.Sprintf("%t", overwrite),
			"keep_dir":         fmt.Sprintf("%t", keepDir),
			"create_subfolder": fmt.Sprintf("%t", createSubfolder),
			"extract_password": password,
		}, nil
	})
	origRunE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if dest == "" {
			return apperr.New("validation_error", "--to is required", 1)
		}
		return origRunE(cmd, args)
	}
	cmd.Flags().StringVar(&dest, "to", "", "Destination folder")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "Overwrite existing files")
	cmd.Flags().BoolVar(&keepDir, "keep-dir", false, "Keep directory structure")
	cmd.Flags().BoolVar(&createSubfolder, "create-subfolder", false, "Create subfolder")
	archivePasswordFlags(cmd, ac, &password)
	cmd.AddCommand(
		newTaskStatusCmd(ac, filestation.APIExtract, "extract", "Check extract status"),
		newTaskStopCmd(ac, filestation.APIExtract, "extract", "Stop extract task"),
	)
	return cmd
}

func newFSCompressCmd(ac *appContext) *cobra.Command {
	var dest string
	var format string
	var level int
	var mode string
	var password string
	cmd := newTaskStartCmd(ac, filestation.APICompress, "compress", "Compress files", "start", cobra.MinimumNArgs(1), func(args []string) (map[string]string, error) {
		j, err := filestation.EncodeJSON(cleanFolderPaths(args))
		if err != nil {
			return nil, err
		}
		return map[string]string{
			"path":           j,
			"dest_file_path": cleanFolderPath(dest),
			"format":         format,
			"level":          fmt.Sprintf("%d", level),
			"mode":           mode,
			"password":       password,
		}, nil
	})
	origRunE := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if dest == "" {
			return apperr.New("validation_error", "--to is required", 1)
		}
		return origRunE(cmd, args)
	}
	cmd.Flags().StringVar(&dest, "to", "", "Destination archive path")
	cmd.Flags().StringVar(&format, "format", "zip", "zip|7z")
	cmd.Flags().IntVar(&level, "level", 5, "Compression level")
	cmd.Flags().StringVar(&mode, "mode", "add", "add|store")
	archivePasswordFlags(cmd, ac, &password)
	cmd.AddCommand(
		newTaskStatusCmd(ac, filestation.APICompress, "compress", "Check compress status"),
		newTaskStopCmd(ac, filestation.APICompress, "compress", "Stop compress task"),
	)
	return cmd
}

func archivePasswordFlags(cmd *cobra.Command, ac *appContext, password *string) {
	f := cmd.Flags()
	f.StringVar(password, "archive-password", "", "Archive password (visible in process list)")
	stdin := f.Bool("archive-password-stdin", false, "Read the archive password from stdin")
	// Keep old invocations from accidentally sending archive secrets to DSM login.
	f.StringVar(password, "password", "", "Legacy archive password")
	_ = f.MarkDeprecated("password", "use --archive-password or --archive-password-stdin")
	cmd.MarkFlagsMutuallyExclusive("password", "archive-password", "archive-password-stdin")
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if !*stdin {
			return nil
		}
		if ac.opts.PasswordStdin || f.Changed("archive-password") || f.Changed("password") {
			return apperr.New("validation_error", "conflicting password sources", 1)
		}
		data, err := io.ReadAll(io.LimitReader(ac.stdin, 65537))
		if err != nil || len(data) > 65536 {
			return apperr.New("validation_error", "cannot read archive password", 1)
		}
		*password = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
		if *password == "" || strings.ContainsAny(*password, "\r\n") {
			return apperr.New("validation_error", "expected one non-empty archive password", 1)
		}
		return nil
	}
}
