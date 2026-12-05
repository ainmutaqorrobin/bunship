// Package tmpl copies the embedded templates (packages/cli/templates) into a generated
// repo. Files ending in .tpl get {{var}} substitution and lose the suffix.
package tmpl

import (
	"io/fs"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	bunship "github.com/ainmutaqorrobin/bunship/packages/cli"
	"github.com/ainmutaqorrobin/bunship/packages/cli/internal/fsx"
)

// Vars are the {{name}} substitutions for .tpl files.
type Vars map[string]string

var varRe = regexp.MustCompile(`\{\{(\w+)\}\}`)

// FS is the template tree, rooted at the templates directory.
var FS = func() fs.FS {
	sub, err := fs.Sub(bunship.Templates, "templates")
	if err != nil {
		panic(err) // the embed directive guarantees the directory exists
	}
	return sub
}()

// Read returns a template's raw content; rel uses forward slashes, e.g. "docker/x.tpl".
func Read(rel string) (string, error) {
	b, err := fs.ReadFile(FS, rel)
	return string(b), err
}

// Render substitutes {{name}} placeholders; unknown names are left as they are.
func Render(content string, vars Vars) string {
	return varRe.ReplaceAllStringFunc(content, func(whole string) string {
		if v, ok := vars[whole[2:len(whole)-2]]; ok {
			return v
		}
		return whole
	})
}

// Copy writes one template to dest; a .tpl source is rendered (dest should omit .tpl).
func Copy(rel, dest string, vars Vars) error {
	content, err := Read(rel)
	if err != nil {
		return err
	}
	if strings.HasSuffix(rel, ".tpl") {
		content = Render(content, vars)
	}
	return fsx.WriteFileLF(dest, content)
}

// CopyDir recursively copies a template directory, rendering and stripping .tpl suffixes.
func CopyDir(relDir, destDir string, vars Vars) error {
	entries, err := fs.ReadDir(FS, relDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		relChild := path.Join(relDir, e.Name())
		if e.IsDir() {
			if err := CopyDir(relChild, filepath.Join(destDir, e.Name()), vars); err != nil {
				return err
			}
			continue
		}
		if err := Copy(relChild, filepath.Join(destDir, strings.TrimSuffix(e.Name(), ".tpl")), vars); err != nil {
			return err
		}
	}
	return nil
}
