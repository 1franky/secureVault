package vault

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1franky/secureVault/internal/files"
)

// newManyFiles crea una carpeta con más archivos que trabajadores.
func newManyFiles(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "muchos")
	for i := range 60 {
		writeFile(t, filepath.Join(root, fmt.Sprint("d", i%3), fmt.Sprint(i)), fmt.Sprint("contenido ", i))
	}
	// Windows puede listar con retraso la fecha de una carpeta recién modificada.
	for _, dir := range []string{"d0", "d1", "d2", ""} {
		if err := os.Chtimes(filepath.Join(root, dir), modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestManyFiles(t *testing.T) {
	v, _ := newVault(t)
	src := newManyFiles(t)

	// Sin bloqueo propio: el detector de carreras falla si los avisos se solapan.
	var read int64
	ctx := files.WithProgress(t.Context(), func(n int) { read += int64(n) })
	r, err := v.Add(ctx, src, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Files != 60 || r.Bytes != v.Size() || read != r.Bytes {
		t.Errorf("informe = %+v, tamaño = %d, leídos = %d", r, v.Size(), read)
	}
	var want, got []string
	_ = filepath.WalkDir(src, func(p string, _ os.DirEntry, _ error) error {
		rel, _ := filepath.Rel(filepath.Dir(src), p)
		want = append(want, filepath.ToSlash(rel))
		return nil
	})
	for _, e := range v.Entries() {
		got = append(got, e.Path)
	}
	if !slices.Equal(got, want) {
		t.Errorf("orden = %q", got)
	}

	dst := filepath.Join(t.TempDir(), "salida")
	if err := v.Restore(ctx, dst); err != nil {
		t.Fatal(err)
	}
	restored, original := snapshot(t, filepath.Join(dst, "muchos")), snapshot(t, src)
	if len(restored) != len(original) {
		t.Errorf("se restauraron %d elementos de %d", len(restored), len(original))
	}
	for p, n := range original {
		if restored[p] != n {
			t.Errorf("%s: restaurado = %+v, original = %+v", p, restored[p], n)
		}
	}

	// Los dañados se informan en el orden del manifiesto.
	var damaged []string
	for i, e := range v.Entries() {
		if !e.IsDir() && i%4 == 0 {
			damaged = append(damaged, e.Path)
			if err := os.Remove(objectPath(v.dir, e.Object)); err != nil {
				t.Fatal(err)
			}
		}
	}
	report, err := v.Verify(ctx)
	if err != nil || !slices.Equal(report.Damaged, damaged) || report.Files != 60-len(damaged) {
		t.Errorf("informe = %+v, error = %v", report, err)
	}
	dst += " 2"
	if err := v.Restore(ctx, dst); err == nil {
		t.Error("se restauró un Vault dañado")
	}
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("quedó un destino incompleto: %v", err)
	}
	assertNoTemps(t, filepath.Dir(dst))
}

func TestCancelWhileAdding(t *testing.T) {
	v, _ := newVault(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reads := 0
	ctx = files.WithProgress(ctx, func(int) {
		if reads++; reads == 40 {
			cancel()
		}
	})
	if _, err := v.Add(ctx, newManyFiles(t), false); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v", err)
	}
	if n := countObjects(t, v); n != 0 || len(v.Entries()) != 0 {
		t.Errorf("quedaron %d objetos y %d entradas", n, len(v.Entries()))
	}
	assertNoTemps(t, filepath.Join(v.dir, objectsDir))
}

func TestParallelError(t *testing.T) {
	fail := errors.New("fallo")
	feedFail := errors.New("fallo del recorrido")
	feed := func(end error) func(func(int) error) error {
		return func(send func(int) error) error {
			for i := range 100 {
				if err := send(i); err != nil {
					return err
				}
			}
			return end
		}
	}
	err := parallel(t.Context(), feed(nil), func(_ context.Context, i int) error {
		if i == 50 {
			return fail
		}
		return nil
	})
	if !errors.Is(err, fail) {
		t.Errorf("error del trabajo = %v", err)
	}
	if err := parallel(t.Context(), feed(feedFail), func(context.Context, int) error { return nil }); !errors.Is(err, feedFail) {
		t.Errorf("error del recorrido = %v", err)
	}
}

// TestSyncBeforePublish comprueba que los nombres se confirman una vez por
// directorio, cuando ya están todos y antes de publicar el resultado.
func TestSyncBeforePublish(t *testing.T) {
	v, id := newVault(t)
	src := newManyFiles(t)
	original := syncDir
	t.Cleanup(func() { syncDir = original })

	var synced []string
	syncDir = func(dir string) {
		synced = append(synced, dir)
		published, err := OpenWithIdentity(v.dir, id)
		if err != nil {
			t.Fatal(err)
		}
		if n := countObjects(t, v); n != 60 || len(published.Entries()) != 0 {
			t.Errorf("al confirmar había %d objetos y %d entradas", n, len(published.Entries()))
		}
	}
	mustAdd(t, v, src)
	if want := []string{filepath.Join(v.dir, objectsDir)}; !slices.Equal(synced, want) {
		t.Errorf("confirmados al añadir = %q", synced)
	}

	dst := filepath.Join(t.TempDir(), "salida")
	synced = nil
	syncDir = func(dir string) {
		synced = append(synced, filepath.Base(dir))
		if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("el destino ya era visible: %v", err)
		}
	}
	if err := v.Restore(t.Context(), dst); err != nil {
		t.Fatal(err)
	}
	if len(synced) != 5 || !slices.Equal(synced[:4], []string{"d2", "d1", "d0", "muchos"}) {
		t.Errorf("confirmados al restaurar = %q", synced)
	}
}
