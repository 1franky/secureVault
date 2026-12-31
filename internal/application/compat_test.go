package application

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/keys"
	"github.com/1franky/secureVault/internal/vault"
)

// TestFormatV1 abre datos creados con la primera versión publicada. No se deben
// regenerar: si esta prueba falla, los usuarios perderían acceso a sus archivos. La
// política está en docs/versiones.md.
func TestFormatV1(t *testing.T) {
	const password = "contraseña de referencia" // Solo protege estos datos de prueba.
	dir := filepath.Join("testdata", "v1")
	identity, err := keys.ReadBackup(filepath.Join(dir, "identidad.age"), password)
	if err != nil {
		t.Fatal(err)
	}

	for name, open := range map[string]func(string) (*vault.Vault, error){
		"identidad":  func(p string) (*vault.Vault, error) { return vault.OpenWithIdentity(p, identity) },
		"contraseña": func(p string) (*vault.Vault, error) { return vault.OpenWithPassword(p, password) },
	} {
		v, err := open(filepath.Join(dir, "ambas.svault"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out := filepath.Join(t.TempDir(), "restaurado")
		if err := v.Restore(t.Context(), out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for path, want := range map[string]string{
			"a.txt":             "hola\n",
			"vacío.txt":         "",
			"programa.sh":       "#!/bin/sh\necho ok\n",
			"Año 2026/niño.txt": "contenido con acentos: áéíóú ñ\n",
		} {
			got, err := os.ReadFile(filepath.Join(out, "Documentos", filepath.FromSlash(path)))
			if err != nil || string(got) != want {
				t.Errorf("%s: %s = %q, error = %v", name, path, got, err)
			}
		}
		if info, err := os.Stat(filepath.Join(out, "Documentos", "Año 2026", "vacía")); err != nil || !info.IsDir() {
			t.Errorf("%s: falta la carpeta vacía, error = %v", name, err)
		}
	}

	for file, id := range map[string]*crypto.Identity{"identidad.sv": identity, "clave.sv": nil} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if id != nil {
			err = crypto.DecryptWithIdentity(&got, bytes.NewReader(data), id)
		} else {
			err = crypto.DecryptWithPassword(&got, bytes.NewReader(data), password)
		}
		if err != nil || got.String() != "hola\n" {
			t.Errorf("%s = %q, error = %v", file, got.String(), err)
		}
	}
}
