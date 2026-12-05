// Package fsx is the only way the CLI writes files. Generated repos are LF-only, UTF-8
// without BOM and end with a newline, which is what keeps `oxfmt --check` green on
// Windows. It also holds the Windows-tolerant delete the cleanup paths need.
package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

// CanonicalizePath resolves symlinks and, on Windows, expands 8.3 short names
// (AINMU~1.ROB) to their long form. Mixing the two spellings makes bun record
// machine-specific relative workspace paths in bun.lock. Works for not-yet-existing
// targets by resolving the nearest existing ancestor.
func CanonicalizePath(path string) string {
	var missing []string
	current := path
	for {
		if _, err := os.Stat(current); err == nil {
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		missing = append([]string{filepath.Base(current)}, missing...)
		current = parent
	}
	real, err := filepath.EvalSymlinks(current)
	if err != nil {
		return path
	}
	return filepath.Join(append([]string{real}, missing...)...)
}

// EnsureDir creates dir and any missing parents.
func EnsureDir(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

// WriteFileLF writes content with LF line endings and exactly one trailing newline
// guaranteed, creating parent directories.
func WriteFileLF(path, content string) error {
	if err := EnsureDir(filepath.Dir(path)); err != nil {
		return err
	}
	lf := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasSuffix(lf, "\n") {
		lf += "\n"
	}
	return os.WriteFile(path, []byte(lf), 0o644)
}

// WriteJSON writes v as JSON.stringify(v, null, 2) would, via WriteFileLF.
func WriteJSON(path string, v any) error {
	s, err := jsonx.Stringify(v)
	if err != nil {
		return err
	}
	return WriteFileLF(path, s)
}

// ReadJSONObject reads a JSON file whose top level is an object, keeping key order.
func ReadJSONObject(path string) (*jsonx.Object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return jsonx.ParseObject(data)
}

// PathExists reports whether path exists (following symlinks).
func PathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// DirState is the state of a would-be target directory.
type DirState int

// DirState values.
const (
	DirMissing DirState = iota
	DirEmpty
	DirNonEmpty
)

// StateOf reports whether path is missing, an empty directory, or a non-empty one.
func StateOf(path string) DirState {
	entries, err := os.ReadDir(path)
	if err != nil {
		return DirMissing
	}
	if len(entries) == 0 {
		return DirEmpty
	}
	return DirNonEmpty
}

// RemoveAll is a recursive delete that survives Windows quirks: git object files are
// read-only, so a plain delete fails (e.g. the nested .git create-expo-app leaves), and
// antivirus or indexers briefly hold handles. It retries, then makes the tree writable.
func RemoveAll(target string) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if err = os.RemoveAll(target); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !errors.Is(err, fs.ErrPermission) && !isBusy(err) {
		return err
	}
	_ = filepath.WalkDir(target, func(p string, d fs.DirEntry, _ error) error {
		if d == nil {
			return nil
		}
		// Deliberately permissive: the tree is about to be deleted, and these modes are
		// only here to clear the read-only bit Windows refuses to delete through.
		if d.IsDir() {
			_ = os.Chmod(p, 0o777) //nolint:gosec // see above
		} else {
			_ = os.Chmod(p, 0o666) //nolint:gosec // see above
		}
		return nil
	})
	for attempt := 0; attempt < 5; attempt++ {
		if err = os.RemoveAll(target); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

func isBusy(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "used by another process") ||
		strings.Contains(msg, "directory not empty") ||
		strings.Contains(msg, "resource busy")
}
