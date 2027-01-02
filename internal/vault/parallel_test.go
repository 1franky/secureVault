package vault

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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

// TestCommitBeforePublish comprueba que todo se confirma una sola vez antes de
// publicar el resultado y que, si eso falla, no se publica nada.
func TestCommitBeforePublish(t *testing.T) {
	v, id := newVault(t)
	src := newManyFiles(t)
	original := commit
	t.Cleanup(func() { commit = original })
	fail := errors.New("fallo del disco")

	var result error
	var calls [][]string
	commit = func(dirs []string, file string) error {
		calls = append(calls, dirs)
		published, err := OpenWithIdentity(v.dir, id)
		if err != nil {
			t.Fatal(err)
		}
		if n := countObjects(t, v); n != 60 || len(published.Entries()) != 0 {
			t.Errorf("al confirmar había %d objetos y %d entradas", n, len(published.Entries()))
		}
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			t.Errorf("archivo = %q, error = %v", file, err)
		}
		return errors.Join(result, original(dirs, file))
	}
	result = fail
	if _, err := v.Add(t.Context(), src, false); !errors.Is(err, fail) {
		t.Errorf("añadir con fallo: error = %v", err)
	}
	if n := countObjects(t, v); n != 0 || len(v.Entries()) != 0 {
		t.Errorf("tras el fallo quedaron %d objetos y %d entradas", n, len(v.Entries()))
	}
	result, calls = nil, nil
	mustAdd(t, v, src)
	if want := [][]string{{filepath.Join(v.dir, objectsDir)}}; !reflect.DeepEqual(calls, want) {
		t.Errorf("confirmados al añadir = %q", calls)
	}

	dst := filepath.Join(t.TempDir(), "salida")
	calls = nil
	commit = func(dirs []string, file string) error {
		calls = append(calls, nil)
		for _, dir := range dirs[1:] {
			calls[len(calls)-1] = append(calls[len(calls)-1], filepath.Base(dir))
		}
		if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("el destino ya era visible: %v", err)
		}
		return errors.Join(result, original(dirs, file))
	}
	result = fail
	if err := v.Restore(t.Context(), dst); !errors.Is(err, fail) {
		t.Errorf("restaurar con fallo: error = %v", err)
	}
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("quedó un destino sin confirmar: %v", err)
	}
	assertNoTemps(t, filepath.Dir(dst))
	result, calls = nil, nil
	if err := v.Restore(t.Context(), dst); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"d2", "d1", "d0", "muchos"}}; !reflect.DeepEqual(calls, want) {
		t.Errorf("confirmados al restaurar = %q", calls)
	}
}

func TestOnlyDirectories(t *testing.T) {
	v, _ := newVault(t)
	src := filepath.Join(t.TempDir(), "vacía")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	mustAdd(t, v, src)
	dst := filepath.Join(t.TempDir(), "salida")
	if err := v.Restore(t.Context(), dst); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dst, "vacía", "sub")); err != nil || !info.IsDir() {
		t.Errorf("carpeta vacía: %v", err)
	}
}
