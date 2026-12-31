package desktop

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/1franky/secureVault/internal/files"
)

const maxRecent = 50

// recentList guarda las rutas de los Vaults usados. Es solo una comodidad: si no se
// puede leer o escribir, la aplicación sigue funcionando con la lista vacía.
type recentList struct {
	path string
	mu   sync.Mutex
}

func (r *recentList) load() []string {
	var list []string
	if data, err := os.ReadFile(r.path); err == nil {
		_ = json.Unmarshal(data, &list)
	}
	return list
}

func (r *recentList) add(path string) {
	r.change(func(list []string) []string {
		list = slices.DeleteFunc(list, func(p string) bool { return p == path })
		list = slices.Insert(list, 0, path)
		return list[:min(len(list), maxRecent)]
	})
}

func (r *recentList) remove(path string) {
	r.change(func(list []string) []string {
		return slices.DeleteFunc(list, func(p string) bool { return p == path })
	})
}

func (r *recentList) change(fn func([]string) []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	data, err := json.Marshal(fn(r.load()))
	if err != nil || os.MkdirAll(filepath.Dir(r.path), 0o700) != nil {
		return
	}
	_ = files.Write(context.Background(), r.path, true, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}
