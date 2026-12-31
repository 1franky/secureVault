package cloud

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

func upload(t *testing.T, d Folder, dir string, replace bool) UploadReport {
	t.Helper()
	r, err := d.Upload(t.Context(), dir, replace)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// checkCopy recupera la copia y comprueba que se abre, se verifica y tiene n archivos.
func checkCopy(t *testing.T, d Folder, name string, n int) {
	t.Helper()
	c, err := d.Find(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "recuperado.svault")
	if err := d.Download(t.Context(), c, dst); err != nil {
		t.Fatal(err)
	}
	checkVault(t, dst, n)
}

func checkVault(t *testing.T, dir string, n int) {
	t.Helper()
	v, err := vault.OpenWithPassword(dir, password)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := v.Verify(t.Context()); err != nil || len(r.Damaged) > 0 {
		t.Fatalf("informe = %+v, error = %v", r, err)
	}
	if got := len(v.Entries()); got != n {
		t.Fatalf("archivos = %d, se esperaban %d", got, n)
	}
}

func TestFolderCopy(t *testing.T) {
	dir, v := newVault(t)
	d := Folder(filepath.Join(t.TempDir(), "copias"))
	if list, err := d.List(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("lista = %v, error = %v", list, err)
	}
	upload(t, d, dir, false)
	checkCopy(t, d, "Fotos", 2)
	checkVault(t, filepath.Join(string(d), "Fotos.svault"), 2) // También se abre en su sitio.

	if _, err := d.Upload(t.Context(), dir, false); !errors.Is(err, domain.ErrDestinationExists) {
		t.Fatalf("error = %v", err)
	}
	add(t, v, "c.txt", "contenido c")
	if _, err := v.Remove(t.Context(), "a.txt"); err != nil {
		t.Fatal(err)
	}
	// Siguen igual b.bin y la clave; cambian el manifiesto y c.txt.
	if r := upload(t, d, dir, true); r.Resumed != 2 || r.Kept != "" {
		t.Fatalf("resultado = %+v", r)
	}
	checkCopy(t, d, "Fotos", 2)
	a, _ := vault.Files(dir)
	b, _ := vault.Files(filepath.Join(string(d), "Fotos.svault"))
	if !slices.Equal(a, b) {
		t.Fatalf("la copia difiere: %v, %v", a, b)
	}
	if list, err := d.List(t.Context()); err != nil || len(list) != 1 || !list[0].Complete || list[0].Files != len(a) {
		t.Fatalf("lista = %+v, error = %v", list, err)
	}
}

func TestFolderKeepsOtherVault(t *testing.T) {
	first, _ := newVault(t)
	second, v := newVault(t)
	add(t, v, "c.txt", "contenido c")
	d := Folder(t.TempDir())
	upload(t, d, first, false)
	r := upload(t, d, second, true)
	if r.Kept == "" {
		t.Fatal("no se conservó la copia del otro Vault")
	}
	checkCopy(t, d, r.Kept, 2)
	checkCopy(t, d, "Fotos", 3)
}

func TestFolderInterruptedUpdate(t *testing.T) {
	dir, v := newVault(t)
	d := Folder(t.TempDir())
	upload(t, d, dir, false)
	add(t, v, "c.bin", strings.Repeat("x", 3<<20))
	add(t, v, "d.bin", strings.Repeat("y", 3<<20))
	if _, err := v.Remove(t.Context(), "a.txt"); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	total := 0
	ctx = files.WithProgress(ctx, func(n int) {
		if total += n; total > 4<<20 {
			cancel()
		}
	})
	if _, err := d.Upload(ctx, dir, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
	// La copia conserva el contenido anterior.
	checkVault(t, filepath.Join(string(d), "Fotos.svault"), 2)
	// Repetir la operación la completa.
	upload(t, d, dir, true)
	checkCopy(t, d, "Fotos", 3)
}

func TestFolderInterruptedFirstCopy(t *testing.T) {
	dir, _ := newVault(t)
	d := Folder(t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	ctx = files.WithProgress(ctx, func(int) { cancel() })
	if _, err := d.Upload(ctx, dir, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
	if left, err := os.ReadDir(string(d)); err != nil || len(left) != 0 {
		t.Fatalf("quedaron restos: %v, error = %v", left, err)
	}
}

func TestFolderNotSynced(t *testing.T) {
	dir, _ := newVault(t)
	d := Folder(t.TempDir())
	upload(t, d, dir, false)
	complete, err := d.Find(t.Context(), "Fotos")
	if err != nil {
		t.Fatal(err)
	}
	copyDir := filepath.Join(string(d), "Fotos.svault")
	objects, err := filepath.Glob(filepath.Join(copyDir, "objects", "*"))
	if err != nil || len(objects) != 2 {
		t.Fatalf("objetos = %v, error = %v", objects, err)
	}
	data, err := os.ReadFile(objects[0])
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "x.svault")
	rejected := func(want error) {
		t.Helper()
		if err := d.Download(t.Context(), complete, dst); !errors.Is(err, want) {
			t.Fatalf("error = %v, se esperaba %v", err, want)
		}
		if _, err := os.Lstat(dst); err == nil {
			t.Fatal("se publicó una copia no válida")
		}
	}

	// Falta un archivo.
	if err := os.Remove(objects[0]); err != nil {
		t.Fatal(err)
	}
	rejected(domain.ErrCopyIncomplete)
	if _, err := d.Find(t.Context(), "Fotos"); !errors.Is(err, domain.ErrCopyIncomplete) {
		t.Fatalf("error = %v", err)
	}
	// Tiene el tamaño correcto, pero otro contenido.
	data[len(data)-1] ^= 1
	if err := os.WriteFile(objects[0], data, 0o600); err != nil {
		t.Fatal(err)
	}
	rejected(domain.ErrCorrupted)
	// Actualizar la copia la repara, y sin índice no hace falta confirmar.
	if err := os.Remove(copyDir + indexExt); err != nil {
		t.Fatal(err)
	}
	rejected(domain.ErrCopyIncomplete)
	upload(t, d, dir, false)
	checkCopy(t, d, "Fotos", 2)
}

func TestFolderUnsafeDestinations(t *testing.T) {
	dir, _ := newVault(t)
	for name, c := range map[string]struct {
		folder string
		want   error
	}{
		"dentro del Vault":     {filepath.Join(dir, "objects"), domain.ErrUnsafePath},
		"junto al original":    {filepath.Dir(dir), domain.ErrSameFile},
		"carpeta sin su padre": {filepath.Join(t.TempDir(), "no", "existe"), os.ErrNotExist},
	} {
		if _, err := Folder(c.folder).Upload(t.Context(), dir, true); !errors.Is(err, c.want) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	// Nunca se toca algo que no sea un Vault.
	d := Folder(t.TempDir())
	other := filepath.Join(string(d), "Fotos.svault")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "nota.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Upload(t.Context(), dir, true); !errors.Is(err, domain.ErrDestinationExists) {
		t.Errorf("error = %v", err)
	}
}
