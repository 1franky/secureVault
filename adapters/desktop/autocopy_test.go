package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1franky/secureVault/internal/cloud"
	"github.com/1franky/secureVault/internal/domain"
)

// waitState espera a que la única copia automática llegue a un estado.
func waitState(t *testing.T, s *Service, want string) AutoCopy {
	t.Helper()
	var last []AutoCopy
	for range 500 {
		list, err := s.AutoCopies()
		if err != nil {
			t.Fatal(err)
		}
		if last = list; len(list) == 1 && list[0].State == want {
			return list[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("estado = %+v, se esperaba %q", last, want)
	return AutoCopy{}
}

func TestAutoCopy(t *testing.T) {
	delay := copyDelay
	copyDelay = 20 * time.Millisecond
	defer func() { copyDelay = delay }()
	s, dir := setup(t)
	path, folder := filepath.Join(dir, "v.svault"), filepath.Join(dir, "copias")
	if _, err := s.CreateVault(t.Context(), path, domain.ModeIdentity, "default", ""); err != nil {
		t.Fatal(err)
	}
	StartAutoCopies(s)
	defer func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Error(err)
		}
	}()
	if err := s.SetAutoCopy(path, folder, true); err != nil {
		t.Fatal(err)
	}
	first := waitState(t, s, copyDone)
	if first.Name != "v.svault" || first.Time == nil {
		t.Fatalf("copia = %+v", first)
	}

	// Un cambio se copia solo.
	if _, err := s.AddToVault(t.Context(), filepath.Join(dir, "docs"), false); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, copyDone)
	same := func() bool {
		st, err := cloud.Folder(folder).State(t.Context(), "v.svault")
		if err != nil {
			t.Fatal(err)
		}
		local, err := cloud.Folder(dir).State(t.Context(), "v.svault")
		if err != nil {
			t.Fatal(err)
		}
		return st.Complete && st.Fingerprint == local.Fingerprint
	}
	if !same() {
		t.Fatal("la copia no está al día")
	}

	// Si la copia pasa a ser otra, no se sobrescribe hasta que el usuario lo pide.
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateVault(t.Context(), filepath.Join(folder, "v.svault"), domain.ModeIdentity, "default", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenVault(path, Credential{Identity: "default"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveFromVault(t.Context(), "docs/a.txt"); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, copyConflict)
	if kept, err := s.CloudUpload(t.Context(), folder, path, true); err != nil || kept == "" {
		t.Fatalf("conservada = %q, error = %v", kept, err)
	}
	waitState(t, s, copyDone)
	if !same() {
		t.Fatal("la copia no está al día")
	}

	if err := s.SetAutoCopy(path, folder, false); err != nil {
		t.Fatal(err)
	}
	if list, err := s.AutoCopies(); err != nil || len(list) != 0 {
		t.Fatalf("copias = %+v, error = %v", list, err)
	}
}

// TestAutoCopyYields comprueba que una copia larga cede el paso al usuario y se retoma.
func TestAutoCopyYields(t *testing.T) {
	delay := copyDelay
	copyDelay = 20 * time.Millisecond
	defer func() { copyDelay = delay }()
	s, dir := setup(t)
	path := filepath.Join(dir, "v.svault")
	if _, err := s.CreateVault(t.Context(), path, domain.ModeIdentity, "default", ""); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "grande"), string(make([]byte, 64<<20)))
	if _, err := s.AddToVault(t.Context(), filepath.Join(dir, "grande"), false); err != nil {
		t.Fatal(err)
	}
	StartAutoCopies(s)
	defer func() { _ = s.ServiceShutdown() }()
	if err := s.SetAutoCopy(path, filepath.Join(dir, "copias"), true); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, copyRunning)
	if _, err := s.AddToVault(t.Context(), filepath.Join(dir, "docs"), false); err != nil {
		t.Fatalf("la copia impidió modificar el Vault: %v", err)
	}
	waitState(t, s, copyDone)
}
