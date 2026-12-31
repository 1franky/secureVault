package cloud

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/1franky/secureVault/internal/cloud/cloudtest"
	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

const password = "contraseña de prueba"

func TestMain(m *testing.M) {
	keyring.MockInit() // Las pruebas nunca tocan el almacén real.
	crypto.UseFastPasswordsInTests()
	os.Exit(m.Run())
}

// connect inicia sesión en un servidor nuevo.
func connect(t *testing.T) (*Client, *cloudtest.Server) {
	t.Helper()
	keyring.MockInit()
	s := cloudtest.New()
	t.Cleanup(s.Close)
	UseServerInTests(s.URL)
	if email, err := Login(t.Context(), []byte(cloudtest.ClientFile), browse); err != nil || email != cloudtest.Email {
		t.Fatalf("correo = %q, error = %v", email, err)
	}
	c, err := Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return c, s
}

func browse(url string) { _ = cloudtest.Browse(url) }

// newVault crea un Vault con dos archivos.
func newVault(t *testing.T) (dir string, v *vault.Vault) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "Fotos.svault")
	v, err := vault.Create(t.Context(), dir, domain.ModePassword, nil, password)
	if err != nil {
		t.Fatal(err)
	}
	add(t, v, "a.txt", "contenido a")
	add(t, v, "b.bin", strings.Repeat("0123456789", 50_000))
	return dir, v
}

func add(t *testing.T, v *vault.Vault, name, content string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(src, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Add(t.Context(), src, false); err != nil {
		t.Fatal(err)
	}
}

// checkDownload descarga el Vault y comprueba que se abre y contiene files archivos.
func checkDownload(t *testing.T, c *Client, want int) {
	t.Helper()
	remote, err := c.Find(t.Context(), "Fotos")
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "copia")
	if err := c.Download(t.Context(), remote, dst); err != nil {
		t.Fatal(err)
	}
	v, err := vault.OpenWithPassword(dst, password)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := v.Verify(t.Context()); err != nil || r.Files != want || len(r.Damaged) > 0 {
		t.Fatalf("informe = %+v, error = %v", r, err)
	}
}

func TestUploadAndDownload(t *testing.T) {
	c, s := connect(t)
	dir, _ := newVault(t)
	// Los archivos ajenos no deben salir del equipo.
	for _, name := range []string{"identidad.age", "keys/otra.age", "objects/nota.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("AGE-SECRET-KEY"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	report, err := c.Upload(t.Context(), dir, false)
	if err != nil || report.Files != 4 || report.Name != "Fotos.svault" || report.Resumed != 0 {
		t.Fatalf("informe = %+v, error = %v", report, err)
	}
	var names []string
	for _, f := range s.Files() {
		names = append(names, f.Name)
		if strings.Contains(string(f.Data), "SECRET") || strings.Contains(string(f.Data), "contenido a") {
			t.Errorf("%s contiene datos sin cifrar", f.Name)
		}
	}
	if slices.Contains(names, "identidad.age") || slices.Contains(names, "otra.age") || slices.Contains(names, "nota.txt") || slices.Contains(names, "lock") {
		t.Errorf("se subieron archivos ajenos: %v", names)
	}
	list, err := c.List(t.Context())
	if err != nil || len(list) != 1 || !list[0].Complete || list[0].Files != 4 || list[0].Bytes != report.Bytes {
		t.Fatalf("lista = %+v, error = %v", list, err)
	}
	checkDownload(t, c, 2)

	if err := c.Download(t.Context(), list[0], dir); !errors.Is(err, domain.ErrDestinationExists) {
		t.Errorf("destino existente: error = %v", err)
	}
	if _, err := c.Find(t.Context(), "Otro"); !errors.Is(err, domain.ErrCloudNotFound) {
		t.Errorf("inexistente: error = %v", err)
	}
	if _, err := c.Upload(t.Context(), t.TempDir(), false); !errors.Is(err, domain.ErrNotVault) {
		t.Errorf("no es un Vault: error = %v", err)
	}
}

func TestReplace(t *testing.T) {
	c, s := connect(t)
	dir, v := newVault(t)
	if _, err := c.Upload(t.Context(), dir, false); err != nil {
		t.Fatal(err)
	}
	add(t, v, "c.txt", "nuevo")
	if _, err := c.Upload(t.Context(), dir, false); !errors.Is(err, domain.ErrDestinationExists) {
		t.Fatalf("sin replace: error = %v", err)
	}
	if _, err := c.Upload(t.Context(), dir, true); err != nil {
		t.Fatal(err)
	}
	checkDownload(t, c, 3)
	trashed := 0
	for _, f := range s.Files() {
		if f.Trashed {
			trashed++
		}
	}
	if trashed != 1 {
		t.Errorf("hay %d elementos en la papelera; se esperaba la carpeta anterior", trashed)
	}
}

func TestNetworkFailures(t *testing.T) {
	c, s := connect(t)
	dir, _ := newVault(t)
	s.Set(func() { s.Unavailable, s.CutUploads, s.LoseReplies = 3, 4, 2 })

	var total, reported int64
	list, err := vault.Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list {
		total += f.Size
	}
	ctx := files.WithProgress(t.Context(), func(n int) { reported += int64(n) })
	if _, err := c.Upload(ctx, dir, false); err != nil {
		t.Fatal(err)
	}
	if reported != total {
		t.Errorf("avance de la subida = %d, se esperaba %d", reported, total)
	}
	if s.Uploads() != 4 {
		t.Errorf("se iniciaron %d subidas para 4 archivos", s.Uploads())
	}

	s.Set(func() { s.Unavailable, s.CutReads = 3, 4 })
	reported = 0
	remote, err := c.Find(t.Context(), "Fotos")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Download(ctx, remote, filepath.Join(t.TempDir(), "x")); err != nil {
		t.Fatal(err)
	}
	if reported != total {
		t.Errorf("avance de la descarga = %d, se esperaba %d", reported, total)
	}
	checkDownload(t, c, 2)
}

func TestResume(t *testing.T) {
	c, s := connect(t)
	dir, v := newVault(t)
	for _, name := range []string{"1", "2", "3", "4", "5", "6", "7", "8"} {
		add(t, v, name, name)
	}
	s.Set(func() { s.Reject, s.RejectAfter = "storageQuotaExceeded", 5 })
	if _, err := c.Upload(t.Context(), dir, false); !errors.Is(err, domain.ErrCloudFull) {
		t.Fatalf("error = %v", err)
	}
	s.Set(func() { s.Reject = "" })
	if list, err := c.List(t.Context()); err != nil || len(list) != 1 || list[0].Complete {
		t.Fatalf("lista = %+v, error = %v", list, err)
	}
	if _, err := c.Find(t.Context(), "Fotos"); !errors.Is(err, domain.ErrCloudNotFound) {
		t.Fatalf("una copia incompleta no se debe poder descargar: error = %v", err)
	}
	add(t, v, "9", "cambio entre intentos")
	report, err := c.Upload(t.Context(), dir, false)
	if err != nil || report.Resumed == 0 || report.Resumed >= report.Files {
		t.Fatalf("informe = %+v, error = %v", report, err)
	}
	checkDownload(t, c, 11)
}

func TestDamagedCopies(t *testing.T) {
	c, s := connect(t)
	dir, _ := newVault(t)
	s.Set(func() { s.Corrupt = true })
	if _, err := c.Upload(t.Context(), dir, false); !errors.Is(err, domain.ErrCorrupted) {
		t.Fatalf("subida alterada: error = %v", err)
	}
	s.Set(func() { s.Corrupt = false })
	if _, err := c.Upload(t.Context(), dir, false); err != nil {
		t.Fatal(err)
	}
	remote, err := c.Find(t.Context(), "Fotos")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range s.Files() {
		if !f.Trashed && f.Name == "manifest.sv" {
			f.Trashed = true
		}
	}
	dst := filepath.Join(t.TempDir(), "x")
	if err := c.Download(t.Context(), remote, dst); !errors.Is(err, domain.ErrCorrupted) {
		t.Fatalf("copia incompleta: error = %v", err)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("se publicó una descarga incompleta")
	}
}

func TestRejected(t *testing.T) {
	c, s := connect(t)
	dir, _ := newVault(t)
	s.Set(func() { s.Reject = "storageQuotaExceeded" })
	if _, err := c.Upload(t.Context(), dir, false); !errors.Is(err, domain.ErrCloudFull) {
		t.Errorf("sin espacio: error = %v", err)
	}
	s.Set(func() { s.Reject = "" })
	s.Set(func() { s.Unavailable = 1000 })
	if _, err := c.List(t.Context()); !errors.Is(err, domain.ErrCloudUnavailable) {
		t.Errorf("sin servicio: error = %v", err)
	}
	s.Set(func() { s.Unavailable, s.Revoked = 0, true })
	c, err := Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.List(t.Context()); !errors.Is(err, domain.ErrCloudLogin) {
		t.Errorf("sesión revocada: error = %v", err)
	}
	s.Close()
	c, err = Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.List(t.Context()); !errors.Is(err, domain.ErrCloudUnavailable) || strings.Contains(err.Error(), "http") {
		t.Errorf("sin conexión: error = %v", err)
	}
}

func TestAccount(t *testing.T) {
	_, s := connect(t)
	if st, err := CurrentStatus(); err != nil || st != (Status{true, true, cloudtest.Email}) {
		t.Fatalf("estado = %+v, error = %v", st, err)
	}
	if err := Logout(); err != nil {
		t.Fatal(err)
	}
	if st, err := CurrentStatus(); err != nil || st != (Status{Configured: true}) {
		t.Fatalf("estado = %+v, error = %v", st, err)
	}
	if _, err := Connect(t.Context()); !errors.Is(err, domain.ErrCloudLogin) {
		t.Fatalf("sin sesión: error = %v", err)
	}
	// La configuración anterior basta para volver a entrar.
	if _, err := Login(t.Context(), nil, browse); err != nil {
		t.Fatal(err)
	}

	s.Set(func() { s.DenyScope = true })
	if _, err := Login(t.Context(), nil, browse); !errors.Is(err, domain.ErrCloudLogin) {
		t.Errorf("permiso no concedido: error = %v", err)
	}
	keyring.MockInit()
	if _, err := Login(t.Context(), nil, browse); !errors.Is(err, domain.ErrCloudClient) {
		t.Errorf("sin credenciales: error = %v", err)
	}
	for _, data := range []string{"", "{}", `{"web":{"client_id":"x"}}`} {
		if _, err := Login(t.Context(), []byte(data), browse); !errors.Is(err, domain.ErrCloudClient) {
			t.Errorf("credenciales %q: error = %v", data, err)
		}
	}
}

func TestLoginIgnoresForeignRequests(t *testing.T) {
	_, _ = connect(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := Login(ctx, nil, func(address string) {
		u, _ := url.Parse(address)
		redirect := u.Query().Get("redirect_uri")
		if !strings.HasPrefix(redirect, "http://127.0.0.1:") {
			t.Errorf("redirección = %s", redirect)
		}
		resp, err := http.Get(redirect + "/?code=ajeno&state=otro")
		if err != nil || resp.StatusCode != http.StatusNotFound {
			t.Errorf("se aceptó una respuesta ajena, error = %v", err)
		} else {
			_ = resp.Body.Close()
		}
		cancel()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v", err)
	}
}

func TestReplaceReusesUnchangedFiles(t *testing.T) {
	c, s := connect(t)
	dir, v := newVault(t)
	if _, err := c.Upload(t.Context(), dir, false); err != nil {
		t.Fatal(err)
	}
	add(t, v, "c.txt", "contenido c")
	before := s.Uploads()
	if _, err := c.Upload(t.Context(), dir, true); err != nil {
		t.Fatal(err)
	}
	if n := s.Uploads() - before; n != 2 { // El objeto nuevo y el manifiesto.
		t.Fatalf("subidas = %d", n)
	}
	// Si Google no permite copiar, se sube todo.
	s.Set(func() { s.DenyCopies = true })
	before = s.Uploads()
	if _, err := c.Upload(t.Context(), dir, true); err != nil {
		t.Fatal(err)
	}
	if n := s.Uploads() - before; n != 5 {
		t.Fatalf("subidas = %d", n)
	}
	found, err := c.Find(t.Context(), "Fotos")
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "r.svault")
	if err := c.Download(t.Context(), found, dst); err != nil {
		t.Fatal(err)
	}
	checkVault(t, dst, 3)
}
