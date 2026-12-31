package autocopy

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/1franky/secureVault/internal/cloud"
	"github.com/1franky/secureVault/internal/cloud/cloudtest"
	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/vault"
)

const password = "contraseña de prueba"

func TestMain(m *testing.M) {
	keyring.MockInit() // Las pruebas nunca tocan el almacén real.
	crypto.UseFastPasswordsInTests()
	os.Exit(m.Run())
}

func add(t *testing.T, dir, name string) {
	t.Helper()
	v, err := vault.OpenWithPassword(dir, password)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("contenido de "+name), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Add(t.Context(), path, false); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, m *Manager, k Key, check, want bool) {
	t.Helper()
	if copied, err := m.Run(t.Context(), k, check); err != nil || copied != want {
		t.Fatalf("copiado = %v, se esperaba %v; error = %v", copied, want, err)
	}
}

// recovered recupera la copia y devuelve cuántos archivos contiene.
func recovered(t *testing.T, k Key) int {
	t.Helper()
	store, err := cloud.Open(t.Context(), k.Folder)
	if err != nil {
		t.Fatal(err)
	}
	c, err := store.Find(t.Context(), filepath.Base(k.Vault))
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "r.svault")
	if err := store.Download(t.Context(), c, dst); err != nil {
		t.Fatal(err)
	}
	v, err := vault.OpenWithPassword(dst, password)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := v.Verify(t.Context()); err != nil || len(r.Damaged) > 0 {
		t.Fatalf("informe = %+v, error = %v", r, err)
	}
	return len(v.Entries())
}

func TestRun(t *testing.T) {
	keyring.MockInit()
	server := cloudtest.New()
	defer server.Close()
	cloud.UseServerInTests(server.URL)
	if _, err := cloud.Login(t.Context(), []byte(cloudtest.ClientFile), func(u string) { _ = cloudtest.Browse(u) }); err != nil {
		t.Fatal(err)
	}
	for name, folder := range map[string]string{"carpeta": filepath.Join(t.TempDir(), "copias"), "Google Drive": ""} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "Fotos.svault")
			if _, err := vault.Create(t.Context(), dir, domain.ModePassword, nil, password); err != nil {
				t.Fatal(err)
			}
			add(t, dir, "a.txt")
			m := New(filepath.Join(t.TempDir(), "config"))
			k, err := NewKey(dir, folder)
			if err != nil {
				t.Fatal(err)
			}
			if err := m.Enable(k); err != nil {
				t.Fatal(err)
			}
			run(t, m, k, true, true)
			run(t, m, k, true, false)
			add(t, dir, "b.txt")
			run(t, m, k, false, true)
			run(t, m, k, false, false)
			if n := recovered(t, k); n != 2 {
				t.Fatalf("archivos = %d", n)
			}

			// Otro equipo cambia la copia: no se sobrescribe.
			other := filepath.Join(t.TempDir(), "Fotos.svault")
			store, err := cloud.Open(t.Context(), folder)
			if err != nil {
				t.Fatal(err)
			}
			c, err := store.Find(t.Context(), "Fotos")
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Download(t.Context(), c, other); err != nil {
				t.Fatal(err)
			}
			add(t, other, "c.txt")
			add(t, other, "d.txt")
			if _, err := store.Upload(t.Context(), other, true); err != nil {
				t.Fatal(err)
			}
			run(t, m, k, false, false) // El Vault local no cambió: no se consulta el destino.
			add(t, dir, "e.txt")
			for _, check := range []bool{false, true} {
				if _, err := m.Run(t.Context(), k, check); !errors.Is(err, domain.ErrCopyConflict) {
					t.Fatalf("error = %v", err)
				}
			}
			if n := recovered(t, k); n != 4 {
				t.Fatalf("archivos = %d", n)
			}
			// Reemplazarla a mano resuelve el conflicto.
			if _, err := store.Upload(t.Context(), dir, true); err != nil {
				t.Fatal(err)
			}
			run(t, m, k, false, false)
			add(t, dir, "f.txt")
			run(t, m, k, false, true)
			if n := recovered(t, k); n != 4 {
				t.Fatalf("archivos = %d", n)
			}

			// Si el Vault desaparece, la copia se conserva.
			if err := os.Rename(dir, dir+".movido"); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Run(t.Context(), k, true); !errors.Is(err, domain.ErrNotVault) {
				t.Fatalf("error = %v", err)
			}
			if n := recovered(t, k); n != 4 {
				t.Fatalf("archivos = %d", n)
			}
			if err := m.Disable(k); err != nil {
				t.Fatal(err)
			}
			if jobs, err := m.Jobs(); err != nil || len(jobs) != 0 {
				t.Fatalf("copias = %v, error = %v", jobs, err)
			}
		})
	}
}

// TestExistingCopy comprueba que activar la copia no reemplaza otra que ya existía.
func TestExistingCopy(t *testing.T) {
	folder := t.TempDir()
	var keys []Key
	for range 2 {
		dir := filepath.Join(t.TempDir(), "Fotos.svault")
		if _, err := vault.Create(t.Context(), dir, domain.ModePassword, nil, password); err != nil {
			t.Fatal(err)
		}
		k, err := NewKey(dir, folder)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k)
	}
	m := New(t.TempDir())
	for _, k := range keys {
		if err := m.Enable(k); err != nil {
			t.Fatal(err)
		}
	}
	run(t, m, keys[0], false, true)
	if _, err := m.Run(t.Context(), keys[1], false); !errors.Is(err, domain.ErrCopyConflict) {
		t.Fatalf("error = %v", err)
	}
}

// TestInterrupted simula un corte cuando la copia ya había llegado al destino, seguido de
// otro cambio en el Vault: no es un conflicto.
func TestInterrupted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Fotos.svault")
	if _, err := vault.Create(t.Context(), dir, domain.ModePassword, nil, password); err != nil {
		t.Fatal(err)
	}
	m := New(t.TempDir())
	k, err := NewKey(dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Enable(k); err != nil {
		t.Fatal(err)
	}
	run(t, m, k, false, true)
	add(t, dir, "a.txt")
	pending, err := vault.Fingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.update(k, func(j *Job) { j.Pending = pending }); err != nil {
		t.Fatal(err)
	}
	if _, err := cloud.Folder(k.Folder).Refresh(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	add(t, dir, "b.txt")
	run(t, m, k, false, true)
	run(t, m, k, true, false)
	if n := recovered(t, k); n != 2 {
		t.Fatalf("archivos = %d", n)
	}
}

// TestConcurrentChanges usa un Manager por tarea, como la aplicación y los comandos.
func TestConcurrentChanges(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Fotos.svault")
	if _, err := vault.Create(t.Context(), dir, domain.ModePassword, nil, password); err != nil {
		t.Fatal(err)
	}
	config, folder := t.TempDir(), t.TempDir()
	const n = 8
	var tasks sync.WaitGroup
	for i := range n {
		tasks.Go(func() {
			m := New(config)
			if err := m.Enable(Key{dir, filepath.Join(folder, strconv.Itoa(i))}); err != nil {
				t.Error(err)
			}
			for range 20 {
				if _, err := m.Jobs(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	tasks.Wait()
	if jobs, err := New(config).Jobs(); err != nil || len(jobs) != n {
		t.Fatalf("copias = %d, error = %v", len(jobs), err)
	}
}
