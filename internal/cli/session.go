package cli

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"synocli/internal/apperr"
	"synocli/internal/config"
	"synocli/internal/httpclient"
	"synocli/internal/output"
	"synocli/internal/synology/apiinfo"
	"synocli/internal/synology/auth"
	"synocli/internal/synology/downloadstation"
	"synocli/internal/synology/filestation"
	"synocli/internal/synology/storage"
	"synocli/internal/synology/system"
)

const synologySession = "synocli"

var taskAPIRe = regexp.MustCompile(`^SYNO\.DownloadStation(\d*)\.Task$`)

func (a *appContext) withSession(cmd *cobra.Command, commandName string, fn func(context.Context, *session) (any, error)) error {
	start := time.Now()
	runOpts, err := a.resolveRuntimeOptions(cmd)
	if err != nil {
		return a.outputError(commandName, "", start, apperr.Wrap("validation_error", "invalid runtime options", 1, err))
	}
	if runOpts.Endpoint == "" {
		return a.outputError(commandName, "", start, apperr.New("validation_error", "endpoint is required via --endpoint or config file", 1))
	}
	u, err := config.ValidateEndpoint(runOpts.Endpoint)
	if err != nil {
		return a.outputError(commandName, "", start, apperr.Wrap("validation_error", "invalid endpoint", 1, err))
	}

	hc, err := httpclient.New(httpclient.Options{InsecureTLS: runOpts.InsecureTLS, Timeout: runOpts.Timeout, Debug: runOpts.Debug, DebugOut: a.err})
	if err != nil {
		return a.outputError(commandName, u.String(), start, apperr.Wrap("internal_error", "initialize http client", 1, err))
	}
	ctx := cmd.Context()

	entries, err := apiinfo.Discover(ctx, u.String(), hc)
	if err != nil {
		// A silent fallback here would degrade every command to default API
		// paths/versions; surface the connectivity problem instead.
		if errors.Is(err, context.DeadlineExceeded) {
			return a.outputError(commandName, u.String(), start, toAppError(err))
		}
		return a.outputError(commandName, u.String(), start, apperr.Wrap("connection_error", "discover DSM APIs", 1, err))
	}
	authPath, authVersion := apiinfo.Select(entries, "SYNO.API.Auth", "/webapi/auth.cgi", 6)
	authVersion = clampVersion(authVersion, 6)
	if entries["SYNO.API.Auth"].MinVersion > authVersion {
		return a.outputError(commandName, u.String(), start, apperr.New("unsupported_api", "compatible DSM auth API unavailable", 1))
	}

	dsAPIName, dsPath, dsVersion := selectDownloadStationAPIs(entries)
	if strings.HasPrefix(commandName, "ds ") && dsVersion == 0 {
		return a.outputError(commandName, u.String(), start, apperr.New("unsupported_api", "compatible Download Station Task API unavailable", 1))
	}

	if runOpts.Debug {
		_, _ = fmt.Fprintf(a.err, "[debug] selected task api=%s path=%s version=%d\n", dsAPIName, dsPath, dsVersion)
	}

	fsAPIs := selectFileStationAPIs(entries)
	sysAPIs := selectSystemAPIs(entries)
	storagePath, storageVer := selectStorageAPI(entries)

	apiVersions := map[string]int{"auth": authVersion, "task": dsVersion}
	for key, api := range fsAPIs {
		apiVersions["fs_"+key] = api.Version
	}
	for key, api := range sysAPIs {
		apiVersions["sys_"+key] = api.Version
	}
	apiVersions["storage"] = storageVer

	authClient := &auth.Client{Endpoint: u.String(), Path: authPath, Version: authVersion, HTTP: hc}

	var sessionPath string
	logoutSID := ""
	defer func() {
		if logoutSID != "" {
			logoutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = authClient.Logout(logoutCtx, logoutSID, synologySession)
		}
	}()

	// loginAndSave resolves credentials if not yet done, logs in, and persists
	// the new SID when reuse_session is enabled. It updates logoutSID so the
	// deferred cleanup knows whether to call Logout on exit.
	loginAndSave := func() (string, error) {
		if runOpts.Password == "" {
			if err := runOpts.ResolvePassword(a.stdin); err != nil {
				return "", a.outputError(commandName, u.String(), start, apperr.Wrap("validation_error", "invalid auth options", 1, err))
			}
		}
		if runOpts.User == "" {
			return "", a.outputError(commandName, u.String(), start, apperr.New("validation_error", "--user is required", 1))
		}
		newSID, loginErr := authClient.Login(ctx, runOpts.User, runOpts.Password, synologySession)
		if loginErr != nil {
			var denied *auth.ErrorResponse
			reason := apperr.Wrap("connection_error", "login request failed", 1, loginErr)
			switch {
			case errors.As(loginErr, &denied) && denied.Code >= 400 && denied.Code < 500:
				reason = apperr.Wrap("auth_failed", "authentication failed", 2, loginErr)
				reason.Details = map[string]any{"synology_code": denied.Code}
			case denied != nil:
				reason = apperr.Wrap("synology_error", "DSM rejected login request", 1, loginErr)
				reason.Details = map[string]any{"synology_code": denied.Code}
			case errors.Is(loginErr, context.DeadlineExceeded):
				reason = apperr.Wrap("timeout", "login timed out", 5, loginErr)
			}
			return "", a.outputError(commandName, u.String(), start, reason)
		}
		if runOpts.ReuseSession {
			newSession := config.Session{SID: newSID, Endpoint: u.String(), User: runOpts.User}
			if writeErr := config.WriteSession(sessionPath, newSession); writeErr != nil {
				if runOpts.Debug {
					_, _ = fmt.Fprintf(a.err, "[debug] write session: %v\n", writeErr)
				}
				logoutSID = newSID
			} else {
				logoutSID = ""
			}
		} else {
			logoutSID = newSID
		}
		return newSID, nil
	}

	var sid string
	if runOpts.ReuseSession {
		sessionPath = config.SessionPathFromConfig(runOpts.ConfigPath)
		if cached, loadErr := config.LoadSession(sessionPath); loadErr != nil {
			if runOpts.Debug {
				_, _ = fmt.Fprintf(a.err, "[debug] load session: %v\n", loadErr)
			}
		} else if cached.SID != "" {
			switch {
			case cached.Endpoint != u.String():
				// The cached SID was issued by a different endpoint; never
				// send its token elsewhere.
			case runOpts.User != "" && cached.User != "" && cached.User != runOpts.User:
				// A different user was requested explicitly; force a fresh
				// login instead of silently acting as the cached identity.
			default:
				sid = cached.SID
				if runOpts.User == "" {
					runOpts.User = cached.User
				}
			}
		}
	}

	cachedLogin := sid != ""
	if cachedLogin && (commandName == "auth ping" || commandName == "auth whoami") && (runOpts.PasswordStdin || cmd.Flags().Changed("password") || runOpts.CredentialsFile != "") {
		sid = ""
		cachedLogin = false
	}
	if sid == "" {
		var err error
		sid, err = loginAndSave()
		if err != nil {
			return err
		}
	}
	a.opts = runOpts

	var lastSess *session
	runWithSID := func(id string) (any, error) {
		dsClient, err := downloadstation.NewClient(u.String(), id, hc, dsPath, dsVersion, dsAPIName)
		if err != nil {
			return nil, apperr.Wrap("internal_error", "initialize download station client", 1, err)
		}
		dsClient.Discovery = entries
		fsClient, err := filestation.NewClient(u.String(), id, hc, fsAPIs)
		if err != nil {
			return nil, apperr.Wrap("internal_error", "initialize file station client", 1, err)
		}
		sysClient, err := system.NewClient(u.String(), id, hc, sysAPIs)
		if err != nil {
			return nil, apperr.Wrap("internal_error", "initialize system client", 1, err)
		}
		storageClient, err := storage.NewClient(u.String(), id, hc, storagePath, storageVer)
		if err != nil {
			return nil, apperr.Wrap("internal_error", "initialize storage client", 1, err)
		}
		lastSess = &session{
			endpoint:      u.String(),
			start:         start,
			entries:       entries,
			dsClient:      dsClient,
			fsClient:      fsClient,
			sysClient:     sysClient,
			storageClient: storageClient,
			apiVersions:   apiVersions,
		}
		if cachedLogin && (commandName == "auth ping" || commandName == "auth whoami") {
			cachedLogin = false
			// Public API discovery cannot establish whether a cached SID is valid.
			if _, ok := entries["SYNO.FileStation.List"]; ok {
				if err := fsClient.Call(ctx, filestation.APIList, "list_share", makeValues("limit", "1"), nil); err != nil {
					return nil, err
				}
			} else if _, err := sysClient.GetSystemInfo(ctx); err != nil {
				return nil, err
			}
		}
		lastSess.fsClient.OnMutation = lastSess.markCommitted
		return fn(ctx, lastSess)
	}

	data, fnErr := runWithSID(sid)

	// Re-login and retry only when the closure has not yet performed a
	// server-side mutation; otherwise a retry would duplicate it (e.g. start a
	// second copy task whose first incarnation is still running).
	if fnErr != nil && runOpts.ReuseSession && isSessionExpiry(fnErr) && (lastSess == nil || !lastSess.committed) {
		_ = config.DeleteSession(sessionPath)
		newSID, err := loginAndSave()
		if err != nil {
			return err
		}
		a.opts = runOpts
		data, fnErr = runWithSID(newSID)
	}

	if fnErr != nil {
		return a.outputError(commandName, u.String(), start, toAppError(fnErr))
	}
	if data == nil {
		return nil
	}
	env := output.NewEnvelope(true, commandName, u.String(), start)
	env.Data = data
	env.Meta.APIVersion = apiVersions
	if err := output.WriteJSON(a.out, env); err != nil {
		return apperr.Wrap("internal_error", "write json output", 1, err)
	}
	return nil
}

// isPerTaskFailure reports whether err is a genuine per-task FileStation error
// (so a batch operation can record that one id failed and continue) rather than
// an infrastructure or expired-session error, which must propagate so the
// caller can retry / re-login.
func isPerTaskFailure(err error) bool {
	var apiErr *filestation.APIError
	return errors.As(err, &apiErr) && !isSessionExpiry(err)
}

func isSessionExpiry(err error) bool {
	var dsErr *downloadstation.APIError
	if errors.As(err, &dsErr) {
		return dsErr.Code == 106 || dsErr.Code == 107 || dsErr.Code == 119
	}
	var fsErr *filestation.APIError
	if errors.As(err, &fsErr) {
		c := fsErr.EffectiveCode()
		return c == 106 || c == 107 || c == 119
	}
	var sysErr *system.APIError
	if errors.As(err, &sysErr) {
		return sysErr.Code == 106 || sysErr.Code == 107 || sysErr.Code == 119
	}
	var stErr *storage.APIError
	if errors.As(err, &stErr) {
		return stErr.Code == 106 || stErr.Code == 107 || stErr.Code == 119
	}
	return false
}

func clampVersion(version, maxSupported int) int {
	if version <= 0 {
		return maxSupported
	}
	if version > maxSupported {
		return maxSupported
	}
	return version
}

func selectDownloadStationAPIs(entries map[string]apiinfo.Entry) (taskName, taskPath string, taskVersion int) {
	type candidate struct {
		name   string
		path   string
		max    int
		suffix int
	}
	var taskCandidates []candidate
	for name, entry := range entries {
		if m := taskAPIRe.FindStringSubmatch(name); m != nil {
			suffix := 0
			if m[1] != "" {
				_, _ = fmt.Sscanf(m[1], "%d", &suffix)
			}
			supported := 3
			if suffix == 2 {
				supported = 2
			} else if suffix != 0 {
				continue
			}
			entry.MaxVersion = min(entry.MaxVersion, supported)
			if entry.MinVersion > entry.MaxVersion || entry.MaxVersion <= 0 || entry.Path == "" {
				continue
			}
			taskCandidates = append(taskCandidates, candidate{name: name, path: "/webapi/" + entry.Path, max: entry.MaxVersion, suffix: suffix})
		}
	}
	sort.Slice(taskCandidates, func(i, j int) bool {
		if taskCandidates[i].suffix != taskCandidates[j].suffix {
			return taskCandidates[i].suffix > taskCandidates[j].suffix
		}
		return taskCandidates[i].max > taskCandidates[j].max
	})
	if len(taskCandidates) > 0 {
		best := taskCandidates[0]
		taskName, taskPath, taskVersion = best.name, best.path, best.max
	}
	return taskName, taskPath, taskVersion
}

func selectFileStationAPIs(entries map[string]apiinfo.Entry) map[string]filestation.APISpec {
	type fsAPI struct {
		key          string
		apiName      string
		fallbackVer  int
		maxSupported int
	}
	catalog := []fsAPI{
		{key: filestation.APIInfo, apiName: "SYNO.FileStation.Info", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APIList, apiName: "SYNO.FileStation.List", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APICreateFolder, apiName: "SYNO.FileStation.CreateFolder", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APIRename, apiName: "SYNO.FileStation.Rename", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APIDelete, apiName: "SYNO.FileStation.Delete", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APICopyMove, apiName: "SYNO.FileStation.CopyMove", fallbackVer: 3, maxSupported: 3},
		{key: filestation.APIUpload, apiName: "SYNO.FileStation.Upload", fallbackVer: 2, maxSupported: 3},
		{key: filestation.APIDownload, apiName: "SYNO.FileStation.Download", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APISearch, apiName: "SYNO.FileStation.Search", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APIDirSize, apiName: "SYNO.FileStation.DirSize", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APIMD5, apiName: "SYNO.FileStation.MD5", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APIExtract, apiName: "SYNO.FileStation.Extract", fallbackVer: 2, maxSupported: 2},
		{key: filestation.APICompress, apiName: "SYNO.FileStation.Compress", fallbackVer: 3, maxSupported: 3},
		{key: filestation.APIBackgroundTask, apiName: "SYNO.FileStation.BackgroundTask", fallbackVer: 3, maxSupported: 3},
	}
	out := make(map[string]filestation.APISpec, len(catalog))
	for _, item := range catalog {
		path, version := apiinfo.Select(entries, item.apiName, "/webapi/entry.cgi", item.fallbackVer)
		version = clampVersion(version, item.maxSupported)
		if entries[item.apiName].MinVersion > version {
			version = -1
		}
		out[item.key] = filestation.APISpec{Name: item.apiName, Path: path, Version: version}
	}
	return out
}

func selectSystemAPIs(entries map[string]apiinfo.Entry) map[string]system.APISpec {
	type sysAPI struct {
		key          string
		apiName      string
		fallbackVer  int
		maxSupported int
	}
	catalog := []sysAPI{
		{key: system.APIDSMInfo, apiName: "SYNO.DSM.Info", fallbackVer: 2, maxSupported: 2},
		{key: system.APISystemInfo, apiName: "SYNO.Core.System", fallbackVer: 3, maxSupported: 3},
		{key: system.APIUtilization, apiName: "SYNO.Core.System.Utilization", fallbackVer: 1, maxSupported: 1},
		{key: system.APINeedReboot, apiName: "SYNO.Core.Hardware.NeedReboot", fallbackVer: 1, maxSupported: 1},
		{key: system.APISystemStatus, apiName: "SYNO.Core.System.Status", fallbackVer: 1, maxSupported: 1},
	}
	out := make(map[string]system.APISpec, len(catalog))
	for _, item := range catalog {
		path, version := apiinfo.Select(entries, item.apiName, "/webapi/entry.cgi", item.fallbackVer)
		version = clampVersion(version, item.maxSupported)
		out[item.key] = system.APISpec{Name: item.apiName, Path: path, Version: version}
	}
	return out
}

func selectStorageAPI(entries map[string]apiinfo.Entry) (string, int) {
	path, version := apiinfo.Select(entries, "SYNO.Storage.CGI.Storage", "/webapi/entry.cgi", 1)
	return path, clampVersion(version, 1)
}
