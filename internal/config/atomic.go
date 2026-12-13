package config

import (
	"os"
	"path/filepath"
)

// WriteFileAtomic0600 writes content through a 0600 temp file and renames it
// into place. os.WriteFile alone would keep the existing (possibly 0644) mode
// when overwriting, leaving the plaintext password readable by other users.
func WriteFileAtomic0600(path string, content []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".synocli-config-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		_ = tmp.Close()
		if !success {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(content); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	success = true
	return nil
}
