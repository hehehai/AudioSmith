package core

import (
	"os"
	"path/filepath"
)

// WriteAtomic creates or replaces path by calling fn on an exclusive temporary
// file in path's directory, applying perm, closing it, and renaming it into
// place. On any error (or panic in fn) the temporary file is removed and path
// is left untouched.
func WriteAtomic(path string, perm os.FileMode, fn func(*os.File) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".audiosmith-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	closed := false
	committed := false
	defer func() {
		if !committed {
			if !closed {
				_ = tmp.Close()
			}
			_ = os.Remove(tmpPath)
		}
	}()
	if err := fn(tmp); err != nil {
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	closed = true
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	committed = true
	return nil
}

// WriteFileAtomic writes data to path atomically with mode perm.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	return WriteAtomic(path, perm, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	})
}
