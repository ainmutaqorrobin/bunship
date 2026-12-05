package fsx_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/jsonx"
)

func TestWriteFileLF(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, content, want string
	}{
		{"CRLF is normalized and a newline appended", "one\r\ntwo", "one\ntwo\n"},
		{"an existing trailing newline is kept, not doubled", "one\n", "one\n"},
		{"empty content becomes one newline", "", "\n"},
		{"lone CR is left alone", "a\rb", "a\rb\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "a", "file.txt") // parent does not exist yet
			if err := fsx.WriteFileLF(path, tt.content); err != nil {
				t.Fatalf("WriteFileLF(%q) error = %v", tt.content, err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile() error = %v", err)
			}
			if len(got) >= 3 && got[0] == 0xef && got[1] == 0xbb && got[2] == 0xbf {
				t.Errorf("WriteFileLF(%q) wrote a UTF-8 BOM", tt.content)
			}
			if string(got) != tt.want {
				t.Errorf("WriteFileLF(%q) wrote %q, want %q", tt.content, got, tt.want)
			}
		})
	}
}

func TestWriteJSONAndReadBack(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pkg.json")
	if err := fsx.WriteJSON(path, jsonx.O("name", "demo", "private", true)); err != nil {
		t.Fatalf("WriteJSON() error = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if want := "{\n  \"name\": \"demo\",\n  \"private\": true\n}\n"; string(raw) != want {
		t.Errorf("WriteJSON() wrote %q, want %q", raw, want)
	}
	o, err := fsx.ReadJSONObject(path)
	if err != nil {
		t.Fatalf("ReadJSONObject() error = %v", err)
	}
	if got := strings.Join(o.Keys(), ","); got != "name,private" {
		t.Errorf("ReadJSONObject() keys = %s, want name,private", got)
	}
}

func TestRemoveAllDeletesReadOnlyFiles(t *testing.T) {
	t.Parallel()
	// Git object files are read-only; a plain delete fails on them on Windows.
	dir := filepath.Join(t.TempDir(), "ro")
	file := filepath.Join(dir, "sub", "obj")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := fsx.RemoveAll(dir); err != nil {
		t.Fatalf("RemoveAll(%s) error = %v", dir, err)
	}
	if fsx.PathExists(dir) {
		t.Errorf("RemoveAll(%s) left the directory in place", dir)
	}
}

func TestCanonicalizePathKeepsMissingSegments(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	target := filepath.Join(tmp, "not-yet", "deeper")
	got := fsx.CanonicalizePath(target)
	if !strings.HasSuffix(got, filepath.Join("not-yet", "deeper")) {
		t.Errorf("CanonicalizePath(%s) = %s, want it to end in not-yet/deeper", target, got)
	}
	if !fsx.PathExists(filepath.Dir(filepath.Dir(got))) {
		t.Errorf("CanonicalizePath(%s) = %s, whose existing ancestor does not exist", target, got)
	}
}

func TestCanonicalizePathResolvesSymlinks(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs Developer Mode on Windows")
	}
	tmp := t.TempDir()
	realDir := filepath.Join(tmp, "real")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Fatal(err)
	}
	wantReal, err := filepath.EvalSymlinks(realDir) // macOS: /var → /private/var
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fsx.CanonicalizePath(filepath.Join(link, "app")), filepath.Join(wantReal, "app"); got != want {
		t.Errorf("CanonicalizePath(link/app) = %s, want %s", got, want)
	}
}

func TestStateOf(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	full := filepath.Join(tmp, "full")
	if err := os.MkdirAll(filepath.Join(full, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		path string
		want fsx.DirState
	}{
		{filepath.Join(tmp, "missing"), fsx.DirMissing},
		{filepath.Join(full, "x"), fsx.DirEmpty},
		{full, fsx.DirNonEmpty},
	}
	for _, tt := range tests {
		if got := fsx.StateOf(tt.path); got != tt.want {
			t.Errorf("StateOf(%s) = %d, want %d", tt.path, got, tt.want)
		}
	}
}
