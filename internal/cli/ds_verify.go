package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"path"
	"strings"

	"synocli/internal/apperr"
	"synocli/internal/synology/filestation"
)

func validateVerification(file, expected string) error {
	_, err := hex.DecodeString(expected)
	if err != nil || len(expected) != sha256.Size*2 || !path.IsAbs(file) || file == "/" || path.Clean(file) != file {
		return apperr.New("validation_error", "use --sha256 with 64 hexadecimal digits and --verify-path with an absolute file path", 1)
	}
	return nil
}

// Stream through File Station without writing a second copy or changing the task.
func verifyDownload(ctx context.Context, c *filestation.Client, destination, file, expected string) (string, error) {
	dir := "/" + strings.Trim(destination, "/")
	if dir == "/" || path.Clean(dir) != dir || !strings.HasPrefix(file, dir+"/") {
		return "", apperr.New("validation_error", "verification file must be inside the reported task destination", 1)
	}
	paths, err := filestation.EncodeJSON([]string{file})
	if err != nil {
		return "", err
	}
	resp, err := c.Download(ctx, makeValues("path", paths, "mode", "download"))
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, resp.Body)
	if err != nil {
		return "", err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		e := apperr.New("checksum_mismatch", "downloaded file does not match the expected SHA-256", 4)
		e.Details = map[string]any{"path": file, "bytes": n, "expected_sha256": expected, "actual_sha256": actual}
		return "", e
	}
	return actual, nil
}
