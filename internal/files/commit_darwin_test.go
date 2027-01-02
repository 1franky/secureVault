package files

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestCommitReportsErrors(t *testing.T) {
	dir := t.TempDir()
	if err := Commit([]string{dir}, filepath.Join(dir, "no existe")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error = %v", err)
	}
}
