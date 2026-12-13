package filestation

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"synocli/internal/apperr"
)

// Exists reports whether remotePath exists and whether it is a directory.
func (c *Client) Exists(ctx context.Context, remotePath string) (exists, isDir bool, err error) {
	j, encErr := EncodeJSON([]string{remotePath})
	if encErr != nil {
		return false, false, encErr
	}
	var out map[string]any
	callErr := c.Call(ctx, APIList, "getinfo", url.Values{"path": {j}}, &out)
	if callErr != nil {
		var apiErr *APIError
		if errors.As(callErr, &apiErr) && (apiErr.Code == 408 || apiErr.SubCode == 408) {
			return false, false, nil
		}
		return false, false, callErr
	}
	files := MapSliceAny(out["files"])
	if len(files) == 0 {
		return false, false, nil
	}
	if code, ok := Int64FromAny(files[0]["code"]); ok && code == 408 {
		return false, false, nil
	}
	dir, err := fileType(files[0])
	return true, dir, err
}

func fileType(file map[string]any) (bool, error) {
	if v, ok := file["code"]; ok {
		code, valid := Int64FromAny(v)
		if !valid {
			return false, apperr.New("validation_error", "invalid file status", 1)
		}
		if code != 0 {
			return false, &APIError{Code: int(code), Path: ValueFromMap(file, "path")}
		}
	}
	switch file["isdir"] {
	case true, "true", "1":
		return true, nil
	case false, "false", "0":
		return false, nil
	}
	return false, apperr.New("validation_error", "file type unknown", 1)
}

// EnsureDir creates dir (and all parents) on the remote if it does not already exist.
func (c *Client) EnsureDir(ctx context.Context, dir string) error {
	return c.ensureDir(ctx, dir, true)
}

func (c *Client) ensureDir(ctx context.Context, dir string, parents bool) error {
	if dir == "" || dir == "/" {
		return nil
	}
	exists, isDir, err := c.Exists(ctx, dir)
	if err != nil {
		return err
	}
	if exists {
		if !isDir {
			return apperr.New("validation_error", fmt.Sprintf("remote path exists and is not dir: %s", dir), 1)
		}
		return nil
	}
	parent := path.Dir(dir)
	name := path.Base(dir)
	nameJSON, err := EncodeJSON([]string{name})
	if err != nil {
		return err
	}
	err = c.Call(ctx, APICreateFolder, "create", url.Values{
		"folder_path":  {parent},
		"name":         {nameJSON},
		"force_parent": {fmt.Sprint(parents)},
	}, nil)
	if err == nil && c.OnMutation != nil {
		c.OnMutation()
	}
	return err
}

// EnsureDeleteSafety returns an error if any of the given paths is a directory
// and recursive is false.
func (c *Client) EnsureDeleteSafety(ctx context.Context, paths []string, recursive bool) error {
	for _, p := range paths {
		if !path.IsAbs(p) || path.Clean(p) == "/" || path.Clean(p) != p {
			return apperr.New("validation_error", "delete requires an absolute non-root path", 1)
		}
	}
	if recursive {
		return nil
	}
	j, err := EncodeJSON(paths)
	if err != nil {
		return err
	}
	var out map[string]any
	if err := c.Call(ctx, APIList, "getinfo", url.Values{"path": {j}, "additional": {`["type"]`}}, &out); err != nil {
		return err
	}
	files := MapSliceAny(out["files"])
	if len(files) != len(paths) {
		return apperr.New("validation_error", "could not verify all paths", 1)
	}
	for i, file := range files {
		if p, ok := file["path"].(string); !ok || p != paths[i] {
			return apperr.New("validation_error", "unexpected path in getinfo", 1)
		}
		isDir, err := fileType(file)
		if err != nil {
			return err
		}
		if isDir {
			return apperr.New("validation_error", "directory deletion requires --recursive/-r", 1)
		}
	}
	return nil
}

// JoinRemote joins a remote base path with an element, normalising slashes.
func JoinRemote(base, elem string) string {
	base = strings.TrimSuffix(base, "/")
	if !strings.HasPrefix(base, "/") {
		base = "/" + base
	}
	return path.Clean(base + "/" + strings.TrimPrefix(filepath.ToSlash(elem), "/"))
}
