package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/1franky/secureVault/internal/cloud"
	"github.com/1franky/secureVault/internal/cloud/cloudtest"
	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
)

const password = "contraseña de prueba"

func TestMain(m *testing.M) {
	keyring.MockInit() // Las pruebas nunca tocan el almacén real.
	crypto.UseFastPasswordsInTests()
	os.Exit(m.Run())
}

func setup(t *testing.T) (s *Service, dir string) {
	t.Helper()
	keyring.MockInit()
	s = NewService("prueba", filepath.Join(t.TempDir(), "config"), func(string, any) {})
	if err := s.GenerateIdentity("default"); err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	write(t, filepath.Join(dir, "docs", "a.txt"), "contenido a")
	return s, dir
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Fatalf("%s = %q, error = %v", path, got, err)
	}
}

func TestFile(t *testing.T) {
	for mode, c := range map[domain.Mode]Credential{
		domain.ModeIdentity: {Identity: "default"},
		domain.ModePassword: {Password: password},
	} {
		t.Run(string(mode), func(t *testing.T) {
			s, dir := setup(t)
			src := filepath.Join(dir, "docs", "a.txt")
			out, err := s.EncryptOutput(src, mode)
			if err != nil {
				t.Fatal(err)
			}
			req := EncryptRequest{Source: src, Output: out, Mode: mode, Identity: "default", Password: password}
			if r, err := s.Encrypt(t.Context(), req); err != nil || r.IsVault {
				t.Fatalf("resultado = %+v, error = %v", r, err)
			}
			if _, err := s.Encrypt(t.Context(), req); !errors.Is(err, domain.ErrDestinationExists) {
				t.Fatalf("repetido: error = %v", err)
			}
			if info, err := s.Inspect(out); err != nil || info.Kind != "encrypted" || info.Mode != mode {
				t.Fatalf("elemento = %+v, error = %v", info, err)
			}
			if err := s.VerifyFile(t.Context(), out, c); err != nil {
				t.Fatal(err)
			}
			if err := s.DecryptFile(t.Context(), out, s.DecryptOutput(out), c); !errors.Is(err, domain.ErrDestinationExists) {
				t.Fatalf("destino existente: error = %v", err)
			}
			dec := filepath.Join(dir, "x")
			if err := s.DecryptFile(t.Context(), out, dec, c); err != nil {
				t.Fatal(err)
			}
			assertContent(t, dec, "contenido a")
		})
	}
}

func TestVault(t *testing.T) {
	s, dir := setup(t)
	docs, out := filepath.Join(dir, "docs"), filepath.Join(dir, "docs.svault")
	r, err := s.Encrypt(t.Context(), EncryptRequest{Source: docs, Output: out, Mode: domain.ModeBoth, Identity: "default", Password: password})
	if err != nil || !r.IsVault || r.Files != 1 {
		t.Fatalf("resultado = %+v, error = %v", r, err)
	}
	if list := s.Vaults(); len(list) != 1 || list[0].Mode != domain.ModeBoth {
		t.Fatalf("recientes = %+v", list)
	}
	if _, err := s.VerifyVault(t.Context()); err == nil {
		t.Fatal("se usó un Vault sin abrirlo")
	}
	if _, err := s.OpenVault(out, Credential{Password: "otra"}); !errors.Is(err, domain.ErrInvalidCredential) {
		t.Fatalf("otra contraseña: error = %v", err)
	}
	if _, err := s.OpenVault(out, Credential{Identity: "default"}); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(dir, "b.txt"), "b")
	added, err := s.AddToVault(t.Context(), filepath.Join(dir, "b.txt"), false)
	if err != nil || added.Contents.Files != 2 {
		t.Fatalf("añadido = %+v, error = %v", added, err)
	}
	if _, err := s.AddToVault(t.Context(), filepath.Join(dir, "b.txt"), false); !errors.Is(err, domain.ErrEntryExists) {
		t.Fatalf("repetido: error = %v", err)
	}
	if c, err := s.RemoveFromVault(t.Context(), "b.txt"); err != nil || c.Files != 1 {
		t.Fatalf("contenido = %+v, error = %v", c, err)
	}
	if v, err := s.VerifyVault(t.Context()); err != nil || v.Files != 1 || len(v.Damaged) != 0 {
		t.Fatalf("verificación = %+v, error = %v", v, err)
	}
	if err := s.ChangeVaultPassword(t.Context(), "corta"); !errors.Is(err, domain.ErrWeakPassword) {
		t.Fatalf("contraseña corta: error = %v", err)
	}
	if err := s.ChangeVaultPassword(t.Context(), "otra contraseña nueva"); err != nil {
		t.Fatal(err)
	}
	if err := s.RestoreVault(t.Context(), s.DecryptOutput(out)); err != nil {
		t.Fatal(err)
	}
	assertContent(t, filepath.Join(dir, "docs-restaurado", "docs", "a.txt"), "contenido a")

	s.CloseVault()
	if _, err := s.RemoveFromVault(t.Context(), "docs"); err == nil {
		t.Fatal("se modificó un Vault cerrado")
	}
	s.ForgetVault(out)
	if list := s.Vaults(); len(list) != 0 {
		t.Fatalf("recientes = %+v", list)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal("quitar de la lista afectó al Vault")
	}
}

func TestAutoLock(t *testing.T) {
	s, dir := setup(t)
	var locked atomic.Int32
	s.emit = func(event string, _ any) {
		if event == EventLocked {
			locked.Add(1)
		}
	}
	if _, err := s.CreateVault(t.Context(), filepath.Join(dir, "v.svault"), domain.ModeIdentity, "default", ""); err != nil {
		t.Fatal(err)
	}
	s.lockIfIdle()
	if s.open == nil || locked.Load() != 0 {
		t.Fatal("se cerró un Vault en uso")
	}
	s.lastUsed = time.Now().Add(-lockAfter)
	s.lockIfIdle()
	if s.open != nil || locked.Load() != 1 {
		t.Fatal("no se cerró un Vault sin uso")
	}
}

// Al cerrar la aplicación no deben quedar temporales con datos sin cifrar.
func TestShutdownCancelsAndCleans(t *testing.T) {
	s, dir := setup(t)
	src, enc, dec := filepath.Join(dir, "grande"), filepath.Join(dir, "grande.sv"), filepath.Join(dir, "salida")
	write(t, src, "")
	if err := os.Truncate(src, 256<<20); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Encrypt(t.Context(), EncryptRequest{Source: src, Output: enc, Mode: domain.ModeIdentity, Identity: "default"}); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1000)
	s.emit = func(string, any) {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	result := make(chan error, 1)
	go func() { result <- s.DecryptFile(context.Background(), enc, dec, Credential{Identity: "default"}) }()
	<-started
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, se esperaba context.Canceled", err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".securevault-*"))
	if _, err := os.Stat(dec); !errors.Is(err, os.ErrNotExist) || len(left) != 0 {
		t.Fatalf("quedaron restos: %v", left)
	}
}

func TestIdentities(t *testing.T) {
	s, dir := setup(t)
	backup := filepath.Join(dir, "respaldo.age")
	if err := s.BackupIdentity(t.Context(), "default", backup, "corta"); !errors.Is(err, domain.ErrWeakPassword) {
		t.Fatalf("contraseña corta: error = %v", err)
	}
	if err := s.BackupIdentity(t.Context(), "default", backup, password); err != nil {
		t.Fatal(err)
	}
	if err := s.ImportIdentity(backup, "copia", password); err != nil {
		t.Fatal(err)
	}
	status := s.Status()
	if len(status.Identities) != 2 || status.Identities[0].Recipient != status.Identities[1].Recipient || status.KeyringError != "" {
		t.Fatalf("estado = %+v", status)
	}
	if data, _ := json.Marshal(status); strings.Contains(string(data), "AGE-SECRET") {
		t.Fatal("el estado incluye la clave privada")
	}

	keyring.MockInitWithError(errors.New("sin almacén"))
	defer keyring.MockInit()
	if status := s.Status(); status.KeyringError == "" || status.Identities == nil {
		t.Fatalf("estado = %+v", status)
	}
}

func TestMarshalError(t *testing.T) {
	var got struct{ Code, Message string }
	if err := json.Unmarshal(MarshalError(domain.ErrInvalidCredential), &got); err != nil || got.Code != "invalid_credential" || got.Message == "" {
		t.Fatalf("resultado = %+v, error = %v", got, err)
	}
}

func TestCloud(t *testing.T) {
	s, dir := setup(t)
	server := cloudtest.New()
	defer server.Close()
	cloud.UseServerInTests(server.URL)
	openBrowser = cloudtest.Browse
	defer func() { openBrowser = cloud.OpenBrowser }()
	client := filepath.Join(dir, "cliente.json")
	write(t, client, cloudtest.ClientFile)
	path := filepath.Join(dir, "v.svault")
	if _, err := s.CreateVault(t.Context(), path, domain.ModeIdentity, "default", ""); err != nil {
		t.Fatal(err)
	}

	if _, err := s.CloudVaults(t.Context(), ""); !errors.Is(err, domain.ErrCloudLogin) {
		t.Fatalf("sin sesión: error = %v", err)
	}
	if err := s.CloudLogin(t.Context(), client); err != nil {
		t.Fatal(err)
	}
	if st, err := s.CloudStatus(); err != nil || !st.LoggedIn || st.Email != cloudtest.Email {
		t.Fatalf("estado = %+v, error = %v", st, err)
	}
	if _, err := s.CloudUpload(t.Context(), "", path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CloudUpload(t.Context(), "", path, false); !errors.Is(err, domain.ErrDestinationExists) {
		t.Fatalf("repetida: error = %v", err)
	}
	if list, err := s.CloudVaults(t.Context(), ""); err != nil || len(list) != 1 || !list[0].Complete {
		t.Fatalf("lista = %+v, error = %v", list, err)
	}
	output := filepath.Join(dir, "copia.svault")
	if err := s.CloudDownload(t.Context(), "", "v.svault", output); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenVault(output, Credential{Identity: "default"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CloudLogout(); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.CloudStatus(); st.LoggedIn || !st.Configured {
		t.Fatalf("estado = %+v", st)
	}
}

func TestCloudFolder(t *testing.T) {
	s, dir := setup(t)
	path, folder := filepath.Join(dir, "v.svault"), filepath.Join(dir, "copias")
	if _, err := s.CreateVault(t.Context(), path, domain.ModeIdentity, "default", ""); err != nil {
		t.Fatal(err)
	}
	if f := s.CloudFolders(); f.Selected != "" || f.Places == nil {
		t.Fatalf("carpetas = %+v", f)
	}
	if err := s.SetCloudFolder(t.Context(), folder); err != nil {
		t.Fatal(err)
	}
	if f := s.CloudFolders(); f.Selected != folder {
		t.Fatalf("carpetas = %+v", f)
	}
	if kept, err := s.CloudUpload(t.Context(), folder, path, false); err != nil || kept != "" {
		t.Fatalf("conservada = %q, error = %v", kept, err)
	}
	if list, err := s.CloudVaults(t.Context(), folder); err != nil || len(list) != 1 || !list[0].Complete {
		t.Fatalf("lista = %+v, error = %v", list, err)
	}
	output := filepath.Join(dir, "copia.svault")
	if err := s.CloudDownload(t.Context(), folder, "v.svault", output); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenVault(output, Credential{Identity: "default"}); err != nil {
		t.Fatal(err)
	}
}
