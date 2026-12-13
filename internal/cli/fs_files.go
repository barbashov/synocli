package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"synocli/internal/apperr"
	"synocli/internal/cmdutil"
	"synocli/internal/output"
	"synocli/internal/synology/filestation"
)

func newFSSharesCmd(ac *appContext) *cobra.Command {
	return &cobra.Command{
		Use:   "shares",
		Short: "List shared folders",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return ac.withSession(cmd, joinCommand("fs", "shares"), func(ctx context.Context, s *session) (any, error) {
				params := makeValues("offset", "0", "limit", "0")
				var out map[string]any
				if err := s.fsClient.Call(ctx, filestation.APIList, "list_share", params, &out); err != nil {
					return nil, err
				}
				if ac.opts.JSON {
					return out, nil
				}
				shares := filestation.MapSliceAny(out["shares"])
				rows := make([][]string, 0, len(shares))
				for _, sh := range shares {
					rows = append(rows, []string{filestation.ValueFromMap(sh, "name"), filestation.ValueFromMap(sh, "path")})
				}
				cmdutil.PrintKVBlock(ac.out, "Shares", []cmdutil.KVField{{Label: "Count", Value: fmt.Sprintf("%d", len(shares))}})
				cmdutil.PrintTable(ac.out, []string{"Name", "Path"}, rows)
				return nil, nil
			})
		},
	}
}

func newFSListCmd(ac *appContext) *cobra.Command {
	var offset, limit int
	var sortBy, sortDirection, pattern, filetype string
	var recursive bool
	var additional []string
	var watch bool
	var interval time.Duration
	cmd := &cobra.Command{
		Use:     "list <folder-path>",
		Aliases: []string{"ls"},
		Short:   "List files in folder",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if offset < 0 {
				return apperr.New("validation_error", "--offset must be >= 0", 1)
			}
			if limit < 0 {
				return apperr.New("validation_error", "--limit must be >= 0", 1)
			}
			if watch {
				if err := validatePositiveDuration("--interval", interval); err != nil {
					return err
				}
			}
			return ac.withSession(cmd, joinCommand("fs", "list"), func(ctx context.Context, s *session) (any, error) {
				buildParams := func() (mapValues, error) {
					params := makeValues("folder_path", cleanFolderPath(args[0]))
					params.Set("offset", fmt.Sprintf("%d", offset))
					params.Set("limit", fmt.Sprintf("%d", limit))
					if sortBy != "" {
						params.Set("sort_by", sortBy)
					}
					if sortDirection != "" {
						params.Set("sort_direction", sortDirection)
					}
					if pattern != "" {
						params.Set("pattern", pattern)
					}
					if filetype != "" {
						params.Set("filetype", filetype)
					}
					params.Set("recursive", fmt.Sprintf("%t", recursive))
					if len(additional) > 0 {
						j, err := filestation.EncodeJSON(additional)
						if err != nil {
							return nil, err
						}
						params.Set("additional", j)
					}
					return params, nil
				}
				if watch {
					ui := cmdutil.NewHumanUI(ac.out)
					return nil, cmdutil.PollLoop(ctx, interval, func() error {
						params, err := buildParams()
						if err != nil {
							return err
						}
						var out map[string]any
						if err := s.fsClient.Call(ctx, filestation.APIList, "list", params, &out); err != nil {
							return err
						}
						if ac.opts.JSON {
							env := output.NewEnvelope(true, joinCommand("fs", "list"), s.endpoint, s.start)
							env.Meta.APIVersion = s.apiVersions
							env.Data = map[string]any{"event": "snapshot", "mode": "folder", "path": args[0], "snapshot": out}
							return output.WriteJSONLine(ac.out, env)
						}
						if ui.Tty {
							_, _ = fmt.Fprint(ac.out, cmdutil.AnsiClearScreen)
						}
						files := filestation.MapSliceAny(out["files"])
						rows := make([][]string, 0, len(files))
						for _, f := range files {
							rows = append(rows, []string{
								filestation.ValueFromMap(f, "name"),
								filestation.ValueFromMap(f, "path"),
								fsListSizeDisplay(f),
								fsListMTimeDisplay(f),
							})
						}
						cmdutil.PrintKVBlock(ac.out, "Folder", []cmdutil.KVField{{Label: "Timestamp", Value: time.Now().Format(time.RFC3339)}, {Label: "Path", Value: args[0]}, {Label: "Entries", Value: fmt.Sprintf("%d", len(files))}})
						cmdutil.PrintTable(ac.out, []string{"Name", "Path", "Size", "MTime"}, rows)
						return nil
					})
				}
				params, err := buildParams()
				if err != nil {
					return nil, err
				}
				var out map[string]any
				if err := s.fsClient.Call(ctx, filestation.APIList, "list", params, &out); err != nil {
					return nil, err
				}
				if ac.opts.JSON {
					return out, nil
				}
				files := filestation.MapSliceAny(out["files"])
				rows := make([][]string, 0, len(files))
				for _, f := range files {
					rows = append(rows, []string{
						filestation.ValueFromMap(f, "name"),
						filestation.ValueFromMap(f, "path"),
						fsListSizeDisplay(f),
						fsListMTimeDisplay(f),
					})
				}
				cmdutil.PrintKVBlock(ac.out, "Folder", []cmdutil.KVField{{Label: "Path", Value: args[0]}, {Label: "Entries", Value: fmt.Sprintf("%d", len(files))}})
				cmdutil.PrintTable(ac.out, []string{"Name", "Path", "Size", "MTime"}, rows)
				return nil, nil
			})
		},
	}
	cmd.Flags().IntVar(&offset, "offset", 0, "Offset")
	cmd.Flags().IntVar(&limit, "limit", 0, "Limit (0 means all)")
	cmd.Flags().StringVar(&sortBy, "sort-by", "", "Sort by")
	cmd.Flags().StringVar(&sortDirection, "sort-direction", "", "Sort direction asc/desc")
	cmd.Flags().StringVar(&pattern, "pattern", "", "Name pattern")
	cmd.Flags().StringVar(&filetype, "file-type", "", "file/dir/all")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, "Recursive listing")
	cmd.Flags().StringSliceVar(&additional, "additional", []string{"real_path", "size", "time", "type"}, "Additional fields")
	cmd.Flags().BoolVar(&watch, "watch", false, "Continuous polling mode")
	cmd.Flags().DurationVar(&interval, "interval", 2*time.Second, "Polling interval")
	return cmd
}

func newFSGetCmd(ac *appContext) *cobra.Command {
	var additional []string
	cmd := &cobra.Command{
		Use:   "get <path> [<path>...]",
		Short: "Get file info",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return ac.withSession(cmd, joinCommand("fs", "get"), func(ctx context.Context, s *session) (any, error) {
				pathsJSON, err := filestation.EncodeJSON(cleanFolderPaths(args))
				if err != nil {
					return nil, err
				}
				params := makeValues("path", pathsJSON)
				if len(additional) > 0 {
					j, err := filestation.EncodeJSON(additional)
					if err != nil {
						return nil, err
					}
					params.Set("additional", j)
				}
				var out map[string]any
				if err := s.fsClient.Call(ctx, filestation.APIList, "getinfo", params, &out); err != nil {
					return nil, err
				}
				// getinfo can report success with per-entry error codes (e.g.
				// 408 for a missing path) instead of a top-level error.
				files := filestation.MapSliceAny(out["files"])
				failedAll := len(files) > 0
				for _, f := range files {
					if fsFileErrorCode(f) == 0 {
						failedAll = false
						break
					}
				}
				if failedAll {
					first := files[0]
					failure := &filestation.APIError{Code: fsFileErrorCode(first), Path: filestation.ValueFromMap(first, "path")}
					for _, f := range files {
						failure.Failures = append(failure.Failures, filestation.PathError{Path: filestation.ValueFromMap(f, "path"), Code: fsFileErrorCode(f)})
					}
					return nil, failure
				}
				if ac.opts.JSON {
					return out, nil
				}
				rows := make([][]string, 0, len(files))
				for _, f := range files {
					if code := fsFileErrorCode(f); code != 0 {
						errMsg := fmt.Sprintf("<error %d: %s>", code, filestation.ErrorMessage(code))
						rows = append(rows, []string{filestation.ValueFromMap(f, "path"), filestation.ValueFromMap(f, "name"), errMsg, "-"})
						continue
					}
					size := fsListSizeDisplay(f)
					rows = append(rows, []string{filestation.ValueFromMap(f, "path"), filestation.ValueFromMap(f, "name"), filestation.ValueFromMap(f, "isdir"), size})
				}
				cmdutil.PrintTable(ac.out, []string{"Path", "Name", "Dir", "Size"}, rows)
				return nil, nil
			})
		},
	}
	cmd.Flags().StringSliceVar(&additional, "additional", []string{"real_path", "size", "time", "type", "perm"}, "Additional fields")
	return cmd
}

func newFSMkdirCmd(ac *appContext) *cobra.Command {
	var parents bool
	cmd := &cobra.Command{
		Use:   "mkdir <parent-path> <name> [<name>...]",
		Short: "Create folder(s)",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return ac.withSession(cmd, joinCommand("fs", "mkdir"), func(ctx context.Context, s *session) (any, error) {
				namesJSON, err := filestation.EncodeJSON(args[1:])
				if err != nil {
					return nil, err
				}
				params := makeValues("folder_path", cleanFolderPath(args[0]), "name", namesJSON, "force_parent", fmt.Sprintf("%t", parents))
				var out map[string]any
				if err := s.fsClient.Call(ctx, filestation.APICreateFolder, "create", params, &out); err != nil {
					return nil, err
				}
				if ac.opts.JSON {
					return out, nil
				}
				cmdutil.PrintKVBlock(ac.out, "Create Folder", []cmdutil.KVField{{Label: "Parent", Value: args[0]}, {Label: "Names", Value: strings.Join(args[1:], ", ")}})
				return nil, nil
			})
		},
	}
	cmd.Flags().BoolVar(&parents, "parents", false, "Create parent folders")
	return cmd
}

func newFSRenameCmd(ac *appContext) *cobra.Command {
	return &cobra.Command{
		Use:   "rename <path> <new-name>",
		Short: "Rename file/folder",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return ac.withSession(cmd, joinCommand("fs", "rename"), func(ctx context.Context, s *session) (any, error) {
				pathsJSON, err := filestation.EncodeJSON([]string{cleanFolderPath(args[0])})
				if err != nil {
					return nil, err
				}
				namesJSON, err := filestation.EncodeJSON([]string{args[1]})
				if err != nil {
					return nil, err
				}
				params := makeValues("path", pathsJSON, "name", namesJSON)
				var out map[string]any
				if err := s.fsClient.Call(ctx, filestation.APIRename, "rename", params, &out); err != nil {
					return nil, err
				}
				if ac.opts.JSON {
					return out, nil
				}
				cmdutil.PrintKVBlock(ac.out, "Rename", []cmdutil.KVField{{Label: "Path", Value: args[0]}, {Label: "New Name", Value: args[1]}})
				return nil, nil
			})
		},
	}
}

func newFSCopyCmd(ac *appContext, move bool) *cobra.Command {
	verb := "copy"
	removeSrc := "false"
	if move {
		verb = "move"
		removeSrc = "true"
	}
	var dest string
	var overwrite bool
	var skipExisting bool
	var async bool
	var interval time.Duration
	var maxWait time.Duration
	cmd := &cobra.Command{
		Use:   fmt.Sprintf("%s <path> [<path>...] --to <destination>", verb),
		Short: capitalizeWord(verb) + " files/folders",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if dest == "" {
				return apperr.New("validation_error", "--to is required", 1)
			}
			if overwrite && skipExisting {
				return apperr.New("validation_error", "use only one of --overwrite or --skip-existing", 1)
			}
			if err := validatePositiveDuration("--interval", interval); err != nil {
				return err
			}
			if err := validateNonNegativeDuration("--max-wait", maxWait); err != nil {
				return err
			}
			dest := cleanFolderPath(dest)
			return ac.withSession(cmd, joinCommand("fs", verb), func(ctx context.Context, s *session) (any, error) {
				if err := s.fsClient.EnsureDir(ctx, dest); err != nil {
					return nil, err
				}
				pathsJSON, err := filestation.EncodeJSON(cleanFolderPaths(args))
				if err != nil {
					return nil, err
				}
				params := makeValues("path", pathsJSON, "dest_folder_path", dest, "remove_src", removeSrc)
				if overwrite {
					params.Set("overwrite", "true")
				}
				if skipExisting {
					params.Set("overwrite", "skip")
				}
				var out map[string]any
				if err := s.fsClient.Call(ctx, filestation.APICopyMove, "start", params, &out); err != nil {
					return nil, err
				}
				s.markCommitted()
				taskID := filestation.FirstTaskID(out)
				if taskID == "" {
					return nil, apperr.New("internal_error", "copy/move task id missing", 1)
				}
				if !async {
					status, err := s.fsClient.WaitTask(ctx, filestation.APICopyMove, taskID, interval, maxWait)
					if err != nil {
						return nil, taskError(taskID, err)
					}
					out["status"] = status
					out["waited"] = true
				}
				if ac.opts.JSON {
					out["task_id"] = taskID
					return out, nil
				}
				cmdutil.PrintKVBlock(ac.out, capitalizeWord(verb), []cmdutil.KVField{{Label: "Task ID", Value: taskID}, {Label: "Destination", Value: dest}})
				return nil, nil
			})
		},
	}
	addTransferCommands(cmd, ac, filestation.APICopyMove, verb)
	if move {
		cmd.Aliases = []string{"mv"}
	} else {
		cmd.Aliases = []string{"cp"}
	}
	cmd.Flags().StringVar(&dest, "to", "", "Destination folder path")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "Overwrite existing files")
	cmd.Flags().BoolVar(&skipExisting, "skip-existing", false, "Skip existing files")
	cmd.Flags().BoolVar(&async, "async", false, "Do not wait for completion")
	cmd.Flags().DurationVar(&interval, "interval", 2*time.Second, "Polling interval")
	cmd.Flags().DurationVar(&maxWait, "max-wait", 0, "Maximum wait duration (0 means unlimited)")
	return cmd
}

func newFSDeleteCmd(ac *appContext) *cobra.Command {
	var recursive bool
	var async bool
	cmd := &cobra.Command{
		Use:     "delete <path> [<path>...]",
		Aliases: []string{"rm"},
		Short:   "Delete files/folders",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, p := range args {
				if slices.Contains(strings.Split(p, "/"), "..") {
					return apperr.New("validation_error", "delete path cannot contain ..", 1)
				}
			}
			args = cleanFolderPaths(args)
			return ac.withSession(cmd, joinCommand("fs", "delete"), func(ctx context.Context, s *session) (any, error) {
				if err := s.fsClient.EnsureDeleteSafety(ctx, args, recursive); err != nil {
					return nil, err
				}
				pathsJSON, err := filestation.EncodeJSON(args)
				if err != nil {
					return nil, err
				}
				if !async {
					params := makeValues("path", pathsJSON, "recursive", fmt.Sprintf("%t", recursive))
					out := map[string]any{}
					if err := s.fsClient.Call(ctx, filestation.APIDelete, "delete", params, &out); err != nil {
						return nil, err
					}
					if out == nil {
						out = map[string]any{}
					}
					out["waited"] = true
					if ac.opts.JSON {
						return out, nil
					}
					cmdutil.PrintKVBlock(ac.out, "Delete", []cmdutil.KVField{{Label: "Paths", Value: strings.Join(args, ", ")}})
					return nil, nil
				}
				params := makeValues("path", pathsJSON, "recursive", fmt.Sprintf("%t", recursive))
				var out map[string]any
				if err := s.fsClient.Call(ctx, filestation.APIDelete, "start", params, &out); err != nil {
					return nil, err
				}
				if out == nil {
					out = map[string]any{}
				}
				taskID := filestation.FirstTaskID(out)
				if taskID == "" {
					return nil, apperr.New("internal_error", "delete task id missing", 1)
				}
				out["task_id"] = taskID
				if ac.opts.JSON {
					return out, nil
				}
				cmdutil.PrintKVBlock(ac.out, "Delete", []cmdutil.KVField{{Label: "Task ID", Value: taskID}})
				return nil, nil
			})
		},
	}
	addTransferCommands(cmd, ac, filestation.APIDelete, "delete")
	cmd.Flags().BoolVarP(&recursive, "recursive", "r", false, "Delete directories recursively")
	cmd.Flags().BoolVar(&async, "async", false, "Run async delete task")
	return cmd
}

func newFSUploadCmd(ac *appContext) *cobra.Command {
	var parents bool
	var overwrite bool
	var skipExisting bool
	cmd := &cobra.Command{
		Use:   "upload <local-path> <remote-path>",
		Short: "Upload file or directory",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if overwrite && skipExisting {
				return apperr.New("validation_error", "use only one of --overwrite or --skip-existing", 1)
			}
			args[1] = cleanFolderPath(args[1])
			return ac.withSession(cmd, joinCommand("fs", "upload"), func(ctx context.Context, s *session) (any, error) {
				st, err := os.Lstat(filepath.Clean(args[0]))
				if err == nil && (!st.IsDir() && !st.Mode().IsRegular() || !strings.HasPrefix(args[1], "/")) {
					return nil, apperr.New("validation_error", "upload requires a regular file or directory and an absolute remote path", 1)
				}
				if err != nil {
					return nil, fmt.Errorf("stat local path: %w", err)
				}
				if st.IsDir() {
					res, err := s.fsClient.UploadRecursiveCP(ctx, args[0], args[1], parents, overwrite, skipExisting)
					if err != nil {
						return nil, err
					}
					if ac.opts.JSON {
						return res, nil
					}
					cmdutil.PrintKVBlock(ac.out, "Upload Directory", []cmdutil.KVField{{Label: "Local", Value: args[0]}, {Label: "Remote", Value: args[1]}, {Label: "Files", Value: fmt.Sprintf("%v", res["uploaded_files"])}})
					return nil, nil
				}
				res, err := s.fsClient.UploadOne(ctx, args[0], args[1], parents, overwrite, skipExisting)
				if err != nil {
					return nil, err
				}
				if ac.opts.JSON {
					return res, nil
				}
				cmdutil.PrintKVBlock(ac.out, "Upload", []cmdutil.KVField{{Label: "Local", Value: args[0]}, {Label: "Remote", Value: args[1]}})
				return nil, nil
			})
		},
	}
	cmd.Flags().BoolVar(&parents, "parents", true, "Create parent dirs on remote")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "Overwrite existing files")
	cmd.Flags().BoolVar(&skipExisting, "skip-existing", false, "Skip existing files")
	return cmd
}

func newFSDownloadCmd(ac *appContext) *cobra.Command {
	var outputPath string
	var mode string
	cmd := &cobra.Command{
		Use:   "download <remote-path> [<remote-path>...]",
		Short: "Download file or folder archive",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if outputPath == "" {
				return apperr.New("validation_error", "--output is required", 1)
			}
			return ac.withSession(cmd, joinCommand("fs", "download"), func(ctx context.Context, s *session) (any, error) {
				pathsJSON, err := filestation.EncodeJSON(cleanFolderPaths(args))
				if err != nil {
					return nil, err
				}
				resp, err := s.fsClient.Download(ctx, makeValues("path", pathsJSON, "mode", mode))
				if err != nil {
					// Some DSM builds return a bare HTTP 404. Confirm the path with
					// getinfo so a missing route is not misreported as a missing file.
					if len(args) == 1 && apperr.Details(err)["http_status"] == 404 {
						if exists, _, probeErr := s.fsClient.Exists(ctx, cleanFolderPath(args[0])); probeErr == nil && !exists {
							return nil, &filestation.APIError{Code: 408, Path: args[0]}
						}
					}
					return nil, err
				}
				defer func() { _ = resp.Body.Close() }()
				n, err := streamToFileAtomic(outputPath, resp.Body)
				if err != nil {
					return nil, err
				}
				data := map[string]any{"output": outputPath, "bytes": n, "paths": args}
				if ac.opts.JSON {
					return data, nil
				}
				cmdutil.PrintKVBlock(ac.out, "Download", []cmdutil.KVField{{Label: "Output", Value: outputPath}, {Label: "Bytes", Value: fmt.Sprintf("%d", n)}})
				return nil, nil
			})
		},
	}
	cmd.Flags().StringVar(&outputPath, "output", "", "Output file path")
	cmd.Flags().StringVar(&mode, "mode", "download", "download|open")
	return cmd
}

func fsListSizeDisplay(file map[string]any) string {
	if fsFileIsDir(file) {
		return "<DIR>"
	}
	size := fsFileSize(file)
	if size <= 0 {
		return "0 B"
	}
	return cmdutil.FormatBytes(size)
}

func fsListMTimeDisplay(file map[string]any) string {
	ts := fsFileMTime(file)
	if ts <= 0 {
		return "-"
	}
	t := time.Unix(ts, 0).Local()
	now := time.Now()
	if t.After(now.AddDate(0, -6, 0)) && t.Before(now.AddDate(0, 6, 0)) {
		return t.Format("Jan _2 15:04")
	}
	return t.Format("Jan _2  2006")
}

// fsFileErrorCode extracts the per-entry error code getinfo attaches to
// entries it could not resolve (0 when the entry is valid).
func fsFileErrorCode(file map[string]any) int {
	if n, ok := filestation.Int64FromAny(file["code"]); ok {
		return int(n)
	}
	return 0
}

func fsFileIsDir(file map[string]any) bool {
	if v, ok := file["isdir"].(bool); ok {
		return v
	}
	if v, ok := file["isdir"].(string); ok {
		return strings.EqualFold(v, "true")
	}
	return false
}

func fsFileSize(file map[string]any) int64 {
	if n, ok := filestation.Int64FromAny(file["size"]); ok {
		return n
	}
	if additional, ok := file["additional"].(map[string]any); ok {
		if n, ok := filestation.Int64FromAny(additional["size"]); ok {
			return n
		}
	}
	return 0
}

func fsFileMTime(file map[string]any) int64 {
	if n, ok := filestation.Int64FromAny(file["mtime"]); ok {
		return n
	}
	if additional, ok := file["additional"].(map[string]any); ok {
		if tm, ok := additional["time"].(map[string]any); ok {
			if n, ok := filestation.Int64FromAny(tm["mtime"]); ok {
				return n
			}
		}
	}
	if tm, ok := file["time"].(map[string]any); ok {
		if n, ok := filestation.Int64FromAny(tm["mtime"]); ok {
			return n
		}
	}
	return 0
}

// streamToFileAtomic copies body into a temp file in the same directory as
// outputPath and renames it into place only on success. A mid-stream failure
// therefore never truncates or destroys an existing file at outputPath.
func streamToFileAtomic(outputPath string, body io.Reader) (int64, error) {
	tmp, err := os.CreateTemp(filepath.Dir(outputPath), ".synocli-download-*")
	if err != nil {
		return 0, fmt.Errorf("create output file: %w", err)
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		_ = tmp.Close()
		if !success {
			_ = os.Remove(tmpName)
		}
	}()
	n, err := io.Copy(tmp, body)
	if err != nil {
		return 0, fmt.Errorf("write output file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return 0, fmt.Errorf("close output file: %w", err)
	}
	if err := os.Rename(tmpName, outputPath); err != nil {
		return 0, fmt.Errorf("finalize output file: %w", err)
	}
	success = true
	return n, nil
}

func addTransferCommands(cmd *cobra.Command, ac *appContext, key, verb string) {
	cmd.AddCommand(newTaskStatusCmd(ac, key, verb, "Check "+verb+" status"), newTaskStopCmd(ac, key, verb, "Stop "+verb+" task"))
}
