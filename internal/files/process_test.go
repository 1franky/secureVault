package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1franky/secureVault/internal/domain"
)

func copyAll(w io.Writer, r io.Reader) error {
	_, err := io.Copy(w, r)
	return err
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s contiene %q, se esperaba %q", filepath.Base(path), got, want)
	}
}

// assertFiles comprueba que en dir solo están esos nombres, sin temporales.
func assertFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("archivos = %v, se esperaba %v", got, want)
	}
}

func setup(t *testing.T) (dir, src, dst string) {
	t.Helper()
	dir = t.TempDir()
	src, dst = filepath.Join(dir, "a-origen"), filepath.Join(dir, "b-destino")
	writeFile(t, src, "original")
	return dir, src, dst
}

func TestProcess(t *testing.T) {
	dir, src, dst := setup(t)
	if err := Process(t.Context(), src, dst, false, copyAll); err != nil {
		t.Fatal(err)
	}
	assertContent(t, dst, "original")
	assertContent(t, src, "original")
	assertFiles(t, dir, "a-origen", "b-destino")

	if runtime.GOOS != "windows" {
		info, err := os.Stat(dst)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("permisos = %v, se esperaba 0600", info.Mode().Perm())
		}
	}
}

func TestProcessExistingDestination(t *testing.T) {
	dir, src, dst := setup(t)
	writeFile(t, dst, "previo")

	err := Process(t.Context(), src, dst, false, copyAll)
	if !errors.Is(err, domain.ErrDestinationExists) {
		t.Fatalf("error = %v, se esperaba ErrDestinationExists", err)
	}
	assertContent(t, dst, "previo")

	if err := Process(t.Context(), src, dst, true, copyAll); err != nil {
		t.Fatal(err)
	}
	assertContent(t, dst, "original")
	assertFiles(t, dir, "a-origen", "b-destino")
}

// El destino puede aparecer mientras se procesa el archivo.
func TestProcessDestinationCreatedMeanwhile(t *testing.T) {
	dir, src, dst := setup(t)
	err := Process(t.Context(), src, dst, false, func(w io.Writer, r io.Reader) error {
		writeFile(t, dst, "de otro proceso")
		return copyAll(w, r)
	})
	if !errors.Is(err, domain.ErrDestinationExists) {
		t.Fatalf("error = %v, se esperaba ErrDestinationExists", err)
	}
	assertContent(t, dst, "de otro proceso")
	assertFiles(t, dir, "a-origen", "b-destino")
}

func TestProcessConcurrent(t *testing.T) {
	dir, src, dst := setup(t)
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { errs[i] = Process(t.Context(), src, dst, false, copyAll) })
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case !errors.Is(err, domain.ErrDestinationExists):
			t.Errorf("error inesperado: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("publicaron %d operaciones, se esperaba 1", succeeded)
	}
	assertContent(t, dst, "original")
	assertFiles(t, dir, "a-origen", "b-destino")
}

func TestProcessFailureKeepsDestination(t *testing.T) {
	errTransform := errors.New("fallo a mitad")
	partial := func(w io.Writer, _ io.Reader) error {
		_, _ = io.WriteString(w, "parcial")
		return errTransform
	}
	for _, overwrite := range []bool{false, true} {
		t.Run(fmt.Sprintf("overwrite=%v", overwrite), func(t *testing.T) {
			dir, src, dst := setup(t)
			want := []string{"a-origen"}
			if overwrite {
				writeFile(t, dst, "previo")
				want = append(want, "b-destino")
			}
			if err := Process(t.Context(), src, dst, overwrite, partial); !errors.Is(err, errTransform) {
				t.Fatalf("error = %v", err)
			}
			assertFiles(t, dir, want...)
			assertContent(t, src, "original")
			if overwrite {
				assertContent(t, dst, "previo")
			}
		})
	}
}

func TestProcessCanceled(t *testing.T) {
	tests := map[string]func(cancel func()) func(io.Writer, io.Reader) error{
		"durante la lectura": func(cancel func()) func(io.Writer, io.Reader) error {
			return func(w io.Writer, r io.Reader) error {
				if _, err := io.CopyN(w, r, 1); err != nil {
					return err
				}
				cancel()
				return copyAll(w, r)
			}
		},
		"antes de publicar": func(cancel func()) func(io.Writer, io.Reader) error {
			return func(w io.Writer, r io.Reader) error {
				defer cancel()
				return copyAll(w, r)
			}
		},
	}
	for name, transform := range tests {
		t.Run(name, func(t *testing.T) {
			dir, src, dst := setup(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if err := Process(ctx, src, dst, false, transform(cancel)); !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, se esperaba context.Canceled", err)
			}
			assertFiles(t, dir, "a-origen")
		})
	}
}

func TestProcessSourceChanged(t *testing.T) {
	dir, src, dst := setup(t)
	err := Process(t.Context(), src, dst, false, func(w io.Writer, r io.Reader) error {
		if err := copyAll(w, r); err != nil {
			return err
		}
		later := time.Now().Add(time.Hour)
		return os.Chtimes(src, later, later)
	})
	if !errors.Is(err, domain.ErrSourceChanged) {
		t.Fatalf("error = %v, se esperaba ErrSourceChanged", err)
	}
	assertFiles(t, dir, "a-origen")
}

func TestProcessInvalidPaths(t *testing.T) {
	dir, src, dst := setup(t)
	hardLink := filepath.Join(dir, "c-enlace")
	if err := os.Link(src, hardLink); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		src, dst string
		want     error
	}{
		{"origen inexistente", filepath.Join(dir, "nada"), dst, fs.ErrNotExist},
		{"origen es directorio", dir, dst, domain.ErrNotRegularFile},
		{"destino es directorio", src, t.TempDir(), domain.ErrNotRegularFile},
		{"directorio de destino inexistente", src, filepath.Join(dir, "nada", "x"), fs.ErrNotExist},
		{"mismo archivo", src, src, domain.ErrSameFile},
		{"enlace al mismo archivo", src, hardLink, domain.ErrSameFile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := Process(t.Context(), tt.src, tt.dst, true, copyAll); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, se esperaba %v", err, tt.want)
			}
			assertContent(t, src, "original")
		})
	}
	assertFiles(t, dir, "a-origen", "c-enlace")
}

func TestPublishReserved(t *testing.T) {
	dir, tmp, dst := setup(t)
	if err := publishReserved(tmp, dst); err != nil {
		t.Fatal(err)
	}
	assertContent(t, dst, "original")
	assertFiles(t, dir, "b-destino")

	writeFile(t, tmp, "nuevo")
	if err := publishReserved(tmp, dst); !errors.Is(err, domain.ErrDestinationExists) {
		t.Fatalf("error = %v, se esperaba ErrDestinationExists", err)
	}
	assertContent(t, dst, "original")

	other := filepath.Join(dir, "c-otro")
	if err := publishReserved(filepath.Join(dir, "nada"), other); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, se esperaba ErrNotExist", err)
	}
	assertFiles(t, dir, "a-origen", "b-destino")
}

// TestOpenWaitsForContent simula un archivo que solo está en la nube: las primeras
// lecturas indican el fin del archivo sin entregar nada.
func TestOpenWaitsForContent(t *testing.T) {
	original := readFirst
	defer func() { readFirst = original }()
	src, dst := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	if err := os.WriteFile(src, []byte("contenido"), 0o600); err != nil {
		t.Fatal(err)
	}
	copyAll := func(w io.Writer, r io.Reader) error {
		_, err := io.Copy(w, r)
		return err
	}

	attempts := 0
	readFirst = func(f *os.File) (int, error) {
		if attempts++; attempts < 3 {
			return 0, io.EOF
		}
		return original(f)
	}
	if err := Process(t.Context(), src, dst, false, copyAll); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "contenido" || attempts != 3 {
		t.Fatalf("contenido = %q, intentos = %d, error = %v", got, attempts, err)
	}

	readFirst = func(*os.File) (int, error) { return 0, io.EOF }
	if err := Process(t.Context(), src, dst+"2", false, copyAll); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("error = %v", err)
	}
	if _, err := os.Lstat(dst + "2"); err == nil {
		t.Fatal("se publicó un resultado sin contenido")
	}
}

func TestProcessShortRead(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	if err := os.WriteFile(src, []byte("contenido"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Process(t.Context(), src, dst, false, func(w io.Writer, r io.Reader) error {
		_, err := io.CopyN(w, r, 4)
		return err
	})
	if !errors.Is(err, domain.ErrSourceChanged) {
		t.Fatalf("error = %v", err)
	}
}
