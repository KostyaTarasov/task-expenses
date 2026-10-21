package internal_test

import (
	"go/build"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

const module = "github.com/KostyaTarasov/task-expenses/internal/"

var allowed = map[string][]string{
	"domain":    {},
	"config":    {},
	"app":       {"domain", "app"},
	"adapters":  {"domain"},
	"assistant": {"domain", "app", "adapters/llm"},
	"transport": {"domain", "app", "assistant", "adapters/llm", "adapters/excel"},
	"tsgen":     {"domain", "transport/httpapi"},
}

func layer(path string) string {
	for name := range allowed {
		if path == name || strings.HasPrefix(path, name+"/") {
			return name
		}
	}
	return ""
}

func TestLayersImportOnlyAllowedPackages(t *testing.T) {
	err := filepath.WalkDir(".", func(dir string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() || dir == "." {
			return err
		}
		pkg, err := build.Default.ImportDir(dir, 0)
		if err != nil {
			if _, ok := err.(*build.NoGoError); ok {
				return nil
			}
			return err
		}
		own := layer(filepath.ToSlash(dir))
		if own == "" {
			t.Errorf("%s: пакет вне известных слоёв", dir)
			return nil
		}
		for _, imported := range pkg.Imports {
			target, ok := strings.CutPrefix(imported, module)
			if !ok {
				continue
			}
			permitted := false
			for _, prefix := range allowed[own] {
				if target == prefix || strings.HasPrefix(target, prefix+"/") {
					permitted = true
				}
			}
			if !permitted {
				t.Errorf("%s (%s) не должен импортировать %s", dir, own, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
