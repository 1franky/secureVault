package vault

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/1franky/secureVault/internal/domain"
)

// FuzzParseManifest comprueba que un manifiesto hostil nunca produce rutas que
// salgan del destino ni objetos fuera de su carpeta.
func FuzzParseManifest(f *testing.F) {
	const id = "00112233445566778899aabbccddeeff"
	f.Add([]byte(`{"version":1,"vault_id":"` + id + `","entries":[]}`))
	f.Add([]byte(`{"version":1,"vault_id":"` + id + `","entries":[{"path":"a","type":"dir","modified":"2020-01-01T00:00:00Z"},` +
		`{"path":"a/b","type":"file","modified":"2020-01-01T00:00:00Z","object":"` + id + `","size":1,"sha256":"` + id + id + `"}]}`))
	f.Add([]byte(`{"version":1,"vault_id":"` + id + `","entries":[{"path":"../a","type":"dir"}]}`))
	f.Add([]byte(`{"version":2}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := parseManifest(data)
		if err != nil {
			if !errors.Is(err, domain.ErrCorrupted) && !errors.Is(err, domain.ErrUnsupportedVersion) {
				t.Fatalf("error sin clasificar: %v", err)
			}
			return
		}
		for _, e := range m.Entries {
			if !fs.ValidPath(e.Path) || e.Path == "." {
				t.Fatalf("ruta aceptada: %q", e.Path)
			}
			if !e.IsDir() && filepath.Dir(objectPath("v", e.Object)) != filepath.Join("v", objectsDir) {
				t.Fatalf("objeto aceptado: %q", e.Object)
			}
		}
	})
}
