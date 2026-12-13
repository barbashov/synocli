package filestation

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"synocli/internal/apperr"
)

// UploadOne uploads a single local file into the remote directory remotePath.
func (c *Client) UploadOne(ctx context.Context, localPath, remotePath string, parents, overwrite, skipExisting bool) (map[string]any, error) {
	if skipExisting && c.API(APIUpload).Version < 3 {
		exists, _, err := c.Exists(ctx, JoinRemote(remotePath, filepath.Base(localPath)))
		if err != nil {
			return nil, err
		}
		if exists {
			return map[string]any{"local_path": localPath, "remote_path": remotePath, "skipped": true}, nil
		}
	}
	params, err := c.buildUploadParams(ctx, remotePath, parents, overwrite, skipExisting)
	if err != nil {
		return nil, err
	}
	out, err := c.Upload(ctx, params, localPath)
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	out["local_path"] = localPath
	out["remote_path"] = remotePath
	return out, nil
}

// UploadRecursiveCP uploads localDir into remotePath, mirroring the directory tree.
// If remotePath already exists as a directory the local dir is placed inside it.
func (c *Client) UploadRecursiveCP(ctx context.Context, localDir, remotePath string, parents, overwrite, skipExisting bool) (map[string]any, error) {
	localDir, err := filepath.Abs(localDir)
	if err != nil {
		return nil, err
	}
	if filepath.Base(localDir) == "/" {
		return nil, apperr.New("validation_error", "cannot upload filesystem root", 1)
	}
	err = filepath.WalkDir(localDir, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return apperr.New("validation_error", "refusing to upload non-regular file "+p, 1)
		}
		return ctx.Err()
	})
	if err != nil {
		return nil, err
	}
	exists, isDir, err := c.Exists(ctx, remotePath)
	if err != nil {
		return nil, err
	}
	if exists && !isDir {
		return nil, apperr.New("validation_error", "remote destination exists and is not a directory", 1)
	}
	targetRoot := remotePath
	if exists && isDir {
		targetRoot = JoinRemote(remotePath, filepath.Base(localDir))
	}
	if !exists && !parents && path.Dir(targetRoot) != "/" {
		ex, dir, e := c.Exists(ctx, path.Dir(targetRoot))
		if e != nil {
			return nil, e
		}
		if !ex || !dir {
			return nil, apperr.New("validation_error", "missing destination parent", 1)
		}
	}
	if err := c.ensureDir(ctx, targetRoot, parents); err != nil {
		return nil, err
	}
	var completed []string
	skipped := 0
	err = filepath.WalkDir(localDir, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(localDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		remoteCurrent := JoinRemote(targetRoot, filepath.ToSlash(rel))
		if d.IsDir() {
			return c.EnsureDir(ctx, remoteCurrent)
		}
		// Symlinks would upload content from outside the selected tree, and
		// FIFOs/devices can block an untimed transfer indefinitely.
		if !d.Type().IsRegular() {
			return apperr.New("validation_error", fmt.Sprintf("refusing to upload non-regular file %s (symlinks and special files are not supported)", p), 1)
		}
		parent := path.Dir(remoteCurrent)
		if skipExisting {
			ex, _, err := c.Exists(ctx, remoteCurrent)
			if err != nil {
				return err
			}
			if ex {
				skipped++
				return nil
			}
		}
		params, err := c.buildUploadParams(ctx, parent, parents, overwrite, skipExisting)
		if err != nil {
			return err
		}
		if _, err := c.Upload(ctx, params, p); err != nil {
			return err
		}
		completed = append(completed, remoteCurrent)
		if c.OnMutation != nil {
			c.OnMutation()
		}
		return nil
	})
	if err != nil {
		if len(completed) > 0 {
			e := apperr.Wrap("partial_failure", "directory upload interrupted", 1, err)
			e.Details = map[string]any{"uploaded_paths": completed, "skipped_files": skipped}
			return nil, e
		}
		return nil, err
	}
	return map[string]any{"local_path": localDir, "remote_path": targetRoot, "uploaded_files": len(completed), "skipped_files": skipped}, nil
}

func (c *Client) buildUploadParams(ctx context.Context, remoteDir string, parents, overwrite, skipExisting bool) (map[string]string, error) {
	api := c.API(APIUpload)
	params := map[string]string{"path": remoteDir, "create_parents": fmt.Sprintf("%t", parents)}
	if api.Version >= 3 {
		switch {
		case overwrite:
			params["overwrite"] = "overwrite"
		case skipExisting:
			params["overwrite"] = "skip"
		default:
			params["overwrite"] = "error"
		}
		return params, nil
	}
	if overwrite {
		params["overwrite"] = "true"
	} else {
		params["overwrite"] = "false"
	}
	// Version 2 API has only bool overwrite; skip is handled by caller for recursive mode.
	return params, nil
}
