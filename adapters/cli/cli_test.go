package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/1franky/secureVault/internal/cloud"
	"github.com/1franky/secureVault/internal/cloud/cloudtest"
	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
)

const (
	pass1 = "primera contraseña"
	pass2 = "segunda contraseña"
)

func TestMain(m *testing.M) {
	keyring.MockInit() // Las pruebas nunca tocan el almacén real.
	crypto.UseFastPasswordsInTests()
	os.Exit(m.Run())
}

type result struct {
	exit        int
	out, errOut string
}

// run ejecuta la CLI; cada elemento de passwords es una línea de la entrada.
func run(t *testing.T, passwords []string, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	in := ""
	if passwords != nil {
		args = append(args, "--password-stdin")
		in = strings.Join(passwords, "\n") + "\n"
	}
	exit := Run(t.Context(), "prueba", args, strings.NewReader(in), &out, &errOut)
	for _, secret := range append(passwords, "AGE-SECRET-KEY") {
		if secret != "" && (strings.Contains(out.String(), secret) || strings.Contains(errOut.String(), secret)) {
			t.Fatalf("%v: la salida contiene un secreto", args)
		}
	}
	return result{exit, out.String(), errOut.String()}
}

func ok(t *testing.T, passwords []string, args ...string) result {
	t.Helper()
	r := run(t, passwords, args...)
	if r.exit != 0 {
		t.Fatalf("%v: código %d\n%s%s", args, r.exit, r.out, r.errOut)
	}
	return r
}

func fails(t *testing.T, want int, passwords []string, args ...string) result {
	t.Helper()
	r := run(t, passwords, args...)
	if r.exit != want || r.errOut == "" {
		t.Fatalf("%v: código %d, se esperaba %d\n%s%s", args, r.exit, want, r.out, r.errOut)
	}
	return r
}

// setup crea una carpeta de trabajo y un almacén de claves con una identidad.
func setup(t *testing.T) string {
	t.Helper()
	keyring.MockInit()
	ok(t, nil, "key", "generate")
	dir := t.TempDir()
	write(t, filepath.Join(dir, "docs", "a.txt"), "contenido a")
	write(t, filepath.Join(dir, "docs", "sub", "b.txt"), "contenido b")
	return dir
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

func TestFileCommands(t *testing.T) {
	for _, tt := range []struct {
		mode      string
		passwords []string
	}{{"identity", nil}, {"password", []string{pass1}}} {
		t.Run(tt.mode, func(t *testing.T) {
			dir := setup(t)
			src, enc, dec := filepath.Join(dir, "docs", "a.txt"), filepath.Join(dir, "docs", "a.txt.sv"), filepath.Join(dir, "x")
			ok(t, tt.passwords, "encrypt", src, "--mode", tt.mode)
			fails(t, 5, tt.passwords, "encrypt", src, "--mode", tt.mode)
			ok(t, tt.passwords, "encrypt", src, "--mode", tt.mode, "--overwrite")
			ok(t, tt.passwords, "verify", enc)
			fails(t, 5, tt.passwords, "decrypt", enc)
			ok(t, tt.passwords, "decrypt", enc, "-o", dec)
			assertContent(t, dec, "contenido a")
			assertContent(t, src, "contenido a")

			if err := os.Truncate(enc, 300); err != nil {
				t.Fatal(err)
			}
			fails(t, 4, tt.passwords, "verify", enc)
		})
	}
}

func TestVaultCommands(t *testing.T) {
	dir := setup(t)
	docs, v := filepath.Join(dir, "docs"), filepath.Join(dir, "docs.svault")
	ok(t, []string{pass1}, "encrypt", docs, "--mode", "both")

	// Cada credencial abre el Vault por separado.
	ok(t, nil, "verify", v)
	ok(t, []string{pass1}, "verify", v, "--with", "password")
	fails(t, 3, []string{pass2}, "verify", v, "--with", "password")

	if r := ok(t, nil, "vault", "list", dir); !strings.Contains(r.out, "docs.svault") || !strings.Contains(r.out, "both") {
		t.Fatalf("lista = %q", r.out)
	}
	if r := ok(t, nil, "vault", "inspect", v); !strings.Contains(r.out, "docs/sub/b.txt") || !strings.Contains(r.out, "2 archivos") {
		t.Fatalf("contenido = %q", r.out)
	}

	write(t, filepath.Join(docs, "a.txt"), "cambiado")
	fails(t, 5, nil, "vault", "add", v, docs)
	ok(t, nil, "vault", "add", v, docs, "--replace")
	fails(t, 2, nil, "vault", "remove", v, "docs/sub") // Sin terminal exige --yes.
	fails(t, 7, nil, "vault", "remove", v, "docs/nada", "--yes")
	ok(t, nil, "vault", "remove", v, "docs/sub/", "--yes")

	ok(t, []string{pass1, pass2}, "vault", "password", v, "--with", "password")
	fails(t, 3, []string{pass1}, "verify", v, "--with", "password")

	fails(t, 2, nil, "decrypt", v, "--overwrite")
	ok(t, []string{pass2}, "decrypt", v, "--with", "password")
	restored := filepath.Join(dir, "docs-restaurado")
	assertContent(t, filepath.Join(restored, "docs", "a.txt"), "cambiado")
	if _, err := os.Stat(filepath.Join(restored, "docs", "sub")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("se restauró un elemento quitado")
	}
	fails(t, 5, nil, "decrypt", v)
	ok(t, nil, "vault", "clean", v, "--yes")
}

func TestVaultCreateAndDamage(t *testing.T) {
	dir := setup(t)
	v := filepath.Join(dir, "nuevo.svault")
	ok(t, nil, "vault", "create", filepath.Join(dir, "nuevo"))
	fails(t, 5, nil, "vault", "create", v)
	ok(t, nil, "vault", "add", v, filepath.Join(dir, "docs"), filepath.Join(dir, "docs", "a.txt"))

	objects, err := filepath.Glob(filepath.Join(v, "objects", "*.sv"))
	if err != nil || len(objects) != 3 {
		t.Fatalf("objetos = %v, error = %v", objects, err)
	}
	if err := os.Remove(objects[0]); err != nil {
		t.Fatal(err)
	}
	r := fails(t, 4, nil, "verify", v, "--json")
	var report struct {
		Files   int
		Damaged []string
	}
	if err := json.Unmarshal([]byte(r.out), &report); err != nil || report.Files != 2 || len(report.Damaged) != 1 {
		t.Fatalf("informe = %+v, error = %v", report, err)
	}
}

func TestFailedVaultIsRemoved(t *testing.T) {
	dir := setup(t)
	v := filepath.Join(dir, "docs", "dentro.svault")
	fails(t, 1, nil, "encrypt", filepath.Join(dir, "docs"), "-o", v)
	if _, err := os.Stat(v); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("quedó un Vault incompleto")
	}
}

// Recuperación en otro equipo: solo se dispone del respaldo y de los datos cifrados.
func TestBackupOnAnotherComputer(t *testing.T) {
	dir := setup(t)
	backup, v := filepath.Join(dir, "respaldo.age"), filepath.Join(dir, "docs.svault")
	ok(t, nil, "encrypt", filepath.Join(dir, "docs"))
	fails(t, 2, []string{"corta"}, "key", "backup", "-o", backup)
	ok(t, []string{pass1}, "key", "backup", "-o", backup)
	fails(t, 5, []string{pass1}, "key", "import", backup)

	keyring.MockInit()
	fails(t, 3, nil, "verify", v)
	ok(t, []string{pass1}, "verify", v, "--identity-file", backup)
	fails(t, 3, []string{pass2}, "key", "import", backup)
	ok(t, []string{pass1}, "key", "import", backup)
	ok(t, nil, "verify", v)
}

func TestIdentityFileWithoutKeyring(t *testing.T) {
	dir := setup(t)
	keyring.MockInitWithError(errors.New("sin almacén"))
	defer keyring.MockInit()
	id, src := filepath.Join(dir, "id.age"), filepath.Join(dir, "docs", "a.txt")

	fails(t, 1, nil, "key", "generate")
	ok(t, []string{pass1}, "key", "generate", "--file", id)
	ok(t, []string{pass1}, "encrypt", src, "--identity-file", id)
	ok(t, []string{pass1}, "verify", src+".sv", "--identity-file", id)
	if r := ok(t, nil, "doctor", dir); !strings.Contains(r.out, "no disponible") {
		t.Fatalf("diagnóstico = %q", r.out)
	}
}

func TestBothFallsBackToPassword(t *testing.T) {
	dir := setup(t)
	ok(t, []string{pass1}, "encrypt", filepath.Join(dir, "docs", "a.txt"), "--mode", "both", "-o", filepath.Join(dir, "v"))
	keyring.MockInit()
	ok(t, []string{pass1}, "verify", filepath.Join(dir, "v"))
}

func TestUsageErrors(t *testing.T) {
	dir := setup(t)
	src := filepath.Join(dir, "docs", "a.txt")
	for _, args := range [][]string{
		{"nada"},
		{"key", "nada"},
		{"encrypt"},
		{"encrypt", src, "otro"},
		{"encrypt", src, "--nada"},
		{"encrypt", src, "--mode", "otro"},
		{"encrypt", src, "--mode", "password"}, // No hay terminal.
		{"encrypt", filepath.Join(dir, "docs"), "--overwrite"},
		{"encrypt", src, "--identity", "a", "--identity-file", "b"},
		{"key", "backup"},
		{"decrypt", src},
	} {
		fails(t, 2, nil, args...)
	}
	fails(t, 2, []string{"corta"}, "encrypt", src, "--mode", "password")
	fails(t, 2, []string{""}, "encrypt", src, "--mode", "password")
	fails(t, 7, nil, "encrypt", filepath.Join(dir, "nada"))
	fails(t, 7, nil, "verify", dir)
	fails(t, 4, nil, "verify", src)
}

func TestJSON(t *testing.T) {
	dir := setup(t)
	var value map[string]any
	r := ok(t, nil, "encrypt", filepath.Join(dir, "docs"), "--json")
	if err := json.Unmarshal([]byte(r.out), &value); err != nil || value["files"] != 2.0 || r.errOut != "" {
		t.Fatalf("salida = %q, errores = %q, error = %v", r.out, r.errOut, err)
	}
	var failure struct {
		Error struct{ Code, Message string }
	}
	r = fails(t, 5, nil, "encrypt", filepath.Join(dir, "docs"), "--json")
	if err := json.Unmarshal([]byte(r.errOut), &failure); err != nil || failure.Error.Code != "destination_exists" || r.out != "" {
		t.Fatalf("salida = %q, errores = %q, error = %v", r.out, r.errOut, err)
	}
	for _, args := range [][]string{{"key", "list"}, {"vault", "list", dir}, {"doctor", dir}, {"version"}, {"vault", "inspect", filepath.Join(dir, "docs.svault")}} {
		if r := ok(t, nil, append(args, "--json")...); !json.Valid([]byte(r.out)) {
			t.Errorf("%v: %q no es JSON", args, r.out)
		}
	}
}

func TestCanceled(t *testing.T) {
	dir := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errOut bytes.Buffer
	src := filepath.Join(dir, "docs", "a.txt")
	if exit := Run(ctx, "", []string{"encrypt", src}, strings.NewReader(""), &out, &errOut); exit != 130 {
		t.Fatalf("código = %d: %s", exit, errOut.String())
	}
	if _, err := os.Stat(src + ".sv"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("se publicó un archivo tras cancelar")
	}
}

func TestDoctorFindsTemporaries(t *testing.T) {
	dir := setup(t)
	write(t, filepath.Join(dir, ".securevault-123.tmp"), "resto")
	if r := ok(t, nil, "doctor", dir); !strings.Contains(r.out, ".securevault-123.tmp") {
		t.Fatalf("diagnóstico = %q", r.out)
	}
}

func TestPrintable(t *testing.T) {
	if got := printable("año 1.txt"); got != "año 1.txt" {
		t.Errorf("nombre normal = %q", got)
	}
	if got := printable("a\x1b[2Jb"); strings.Contains(got, "\x1b") {
		t.Errorf("se conserva un carácter de control: %q", got)
	}
}

// Los códigos de salida son públicos: cambiarlos rompe scripts.
func TestExitCodes(t *testing.T) {
	for err, want := range map[error]int{
		errors.New("x"):             1,
		usageError{"x"}:             2,
		domain.ErrInvalidCredential: 3,
		domain.ErrCorrupted:         4,
		domain.ErrDestinationExists: 5,
		domain.ErrVaultBusy:         6,
		os.ErrNotExist:              7,
		context.Canceled:            130,
	} {
		if got, _ := classify(fmt.Errorf("contexto: %w", err)); got != want {
			t.Errorf("%v: código = %d, se esperaba %d", err, got, want)
		}
	}
}

func TestSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1536: "1.5 KiB", 3 << 30: "3.0 GiB", 5 << 50: "5120.0 TiB"} {
		if got := size(n); got != want {
			t.Errorf("size(%d) = %q, se esperaba %q", n, got, want)
		}
	}
}

func TestCloudCommands(t *testing.T) {
	keyring.MockInit()
	s := cloudtest.New()
	defer s.Close()
	cloud.UseServerInTests(s.URL)
	openBrowser = cloudtest.Browse
	defer func() { openBrowser = cloud.OpenBrowser }()
	t.Chdir(t.TempDir())
	if err := os.WriteFile("cliente.json", []byte(cloudtest.ClientFile), 0o600); err != nil {
		t.Fatal(err)
	}
	ok(t, []string{pass1}, "vault", "create", "Fotos", "--mode", "password")

	if r := run(t, nil, "cloud", "login"); r.exit != 2 {
		t.Errorf("sin credenciales: código = %d", r.exit)
	}
	if r := run(t, nil, "cloud", "upload", "Fotos.svault"); r.exit != 3 {
		t.Errorf("sin sesión: código = %d", r.exit)
	}
	ok(t, nil, "cloud", "login", "--client", "cliente.json")
	if r := ok(t, nil, "cloud", "status"); !strings.Contains(r.out, cloudtest.Email) || strings.Contains(r.out, "token") {
		t.Errorf("estado = %q", r.out)
	}
	if r := ok(t, nil, "key", "list", "--json"); strings.Contains(r.out, "google") {
		t.Errorf("la sesión aparece como identidad: %s", r.out)
	}
	ok(t, nil, "cloud", "upload", "Fotos.svault")
	if r := run(t, nil, "cloud", "upload", "Fotos.svault"); r.exit != 5 {
		t.Errorf("copia existente: código = %d", r.exit)
	}
	ok(t, nil, "cloud", "upload", "Fotos.svault", "--replace")
	if r := ok(t, nil, "cloud", "list"); strings.Count(r.out, "Fotos.svault") != 1 {
		t.Errorf("lista = %q", r.out)
	}
	if r := run(t, nil, "cloud", "download", "Fotos"); r.exit != 5 {
		t.Errorf("destino existente: código = %d", r.exit)
	}
	if r := run(t, nil, "cloud", "download", "Otro"); r.exit != 7 {
		t.Errorf("inexistente: código = %d", r.exit)
	}
	ok(t, nil, "cloud", "download", "Fotos", "-o", "copia.svault")
	ok(t, []string{pass1}, "verify", "copia.svault")
	ok(t, nil, "cloud", "logout")
	if r := run(t, nil, "cloud", "list"); r.exit != 3 {
		t.Errorf("tras cerrar sesión: código = %d", r.exit)
	}
}

func TestCloudFolderCommands(t *testing.T) {
	keyring.MockInit()
	t.Chdir(t.TempDir())
	ok(t, []string{pass1}, "vault", "create", "Fotos", "--mode", "password")
	ok(t, nil, "cloud", "folders")
	ok(t, nil, "cloud", "upload", "Fotos.svault", "--folder", "copias")
	if r := run(t, nil, "cloud", "upload", "Fotos.svault", "--folder", "copias"); r.exit != 5 {
		t.Errorf("copia existente: código = %d", r.exit)
	}
	ok(t, nil, "cloud", "upload", "Fotos.svault", "--folder", "copias", "--replace")
	if r := ok(t, nil, "cloud", "list", "--folder", "copias"); strings.Count(r.out, "Fotos.svault") != 1 {
		t.Errorf("lista = %q", r.out)
	}
	ok(t, nil, "cloud", "download", "Fotos", "--folder", "copias", "-o", "copia.svault")
	ok(t, []string{pass1}, "verify", "copia.svault")
	if err := os.Remove("copias/Fotos.svault/manifest.sv"); err != nil {
		t.Fatal(err)
	}
	if r := run(t, nil, "cloud", "download", "Fotos", "--folder", "copias"); r.exit != 7 {
		t.Errorf("sin manifiesto: código = %d", r.exit)
	}
	if r := run(t, nil, "cloud", "list", "--folder", "no/existe"); r.exit != 7 {
		t.Errorf("carpeta inexistente: código = %d", r.exit)
	}
}

func TestCloudAutoCommands(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, dir)
	}
	ok(t, []string{pass1}, "vault", "create", "Fotos", "--mode", "password")
	ok(t, nil, "cloud", "auto", "enable", "Fotos.svault", "--folder", "copias")
	if r := run(t, nil, "cloud", "auto", "enable", "nada.svault"); r.exit != 7 {
		t.Errorf("Vault inexistente: código = %d", r.exit)
	}
	if r := ok(t, nil, "cloud", "auto", "run"); !strings.Contains(r.out, ": copiado") {
		t.Errorf("primera copia = %q", r.out)
	}
	if r := ok(t, nil, "cloud", "auto", "run"); !strings.Contains(r.out, "ya estaba al día") {
		t.Errorf("sin cambios = %q", r.out)
	}
	if r := ok(t, nil, "cloud", "auto", "list", "--json"); !strings.Contains(r.out, "Fotos.svault") || strings.Contains(r.out, `"time":null`) {
		t.Errorf("lista = %q", r.out)
	}
	// Otro Vault ocupa el lugar de la copia.
	if err := os.RemoveAll("copias"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("copias", 0o700); err != nil {
		t.Fatal(err)
	}
	ok(t, []string{pass1}, "vault", "create", "copias/Fotos", "--mode", "password")
	if r := run(t, nil, "cloud", "auto", "run"); r.exit != 5 {
		t.Errorf("conflicto: código = %d", r.exit)
	}
	ok(t, nil, "cloud", "auto", "disable", "Fotos.svault", "--folder", "copias")
	if r := run(t, nil, "cloud", "auto", "disable", "Fotos.svault", "--folder", "copias"); r.exit != 7 {
		t.Errorf("ya desactivada: código = %d", r.exit)
	}
}

func TestSyncCommands(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	t.Chdir(dir)
	computer := func(name string) { // Cada equipo tiene su propia configuración.
		for _, env := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
			t.Setenv(env, filepath.Join(dir, name))
		}
	}
	p := []string{pass1}
	a, b := filepath.Join("a", "Fotos.svault"), filepath.Join("b", "Fotos.svault")
	write(t, "a/uno.txt", "1")
	write(t, "a/dos.txt", "2")
	write(t, "b/uno.txt", "otro")

	computer("a")
	ok(t, p, "vault", "create", a, "--mode", "password")
	ok(t, p, "vault", "add", a, "a/uno.txt", "a/dos.txt")
	fails(t, 2, p, "sync", "start", a)
	fails(t, 7, p, "sync", "run", a)
	ok(t, p, "sync", "start", a, "--folder", "nube")
	fails(t, 5, p, "sync", "start", a, "--folder", "nube")
	if r := ok(t, nil, "sync", "status"); !strings.Contains(r.out, "Fotos.svsync") {
		t.Errorf("estado = %q", r.out)
	}

	computer("b")
	fails(t, 8, p, "sync", "join", "nada", "--folder", "nube")
	fails(t, 3, []string{pass2}, "sync", "join", "Fotos", "--folder", "nube", "-o", b)
	ok(t, p, "sync", "join", "Fotos", "--folder", "nube", "-o", b)
	ok(t, p, "vault", "add", b, "b/uno.txt", "--replace")
	if r := ok(t, p, "sync", "status", b); !strings.Contains(r.out, "este equipo") || !strings.Contains(r.out, "sin sincronizar") {
		t.Errorf("estado = %q", r.out)
	}
	ok(t, p, "sync", "run")

	computer("a")
	if r := ok(t, p, "sync", "run", "--json"); !strings.Contains(r.out, `"received":1`) {
		t.Errorf("sincronización = %q", r.out)
	}
	var deleted struct{ Deleted []struct{ ID, Path string } }
	if err := json.Unmarshal([]byte(ok(t, p, "sync", "deleted", a, "--json").out), &deleted); err != nil || len(deleted.Deleted) != 1 {
		t.Fatalf("eliminados = %+v, %v", deleted, err)
	}
	fails(t, 7, p, "sync", "recover", a, "zzz")
	if r := ok(t, p, "sync", "recover", a, deleted.Deleted[0].ID[:8]); !strings.Contains(r.errOut, "conflicto") {
		t.Errorf("recuperar sobre otra versión no avisa: %q", r.errOut)
	}

	// Sin terminal, una eliminación grande necesita --yes.
	for _, name := range []string{"uno.txt", "dos.txt"} {
		ok(t, p, "vault", "remove", a, name, "--yes")
	}
	fails(t, 2, p, "sync", "run")
	ok(t, p, "sync", "run", "--yes")
	fails(t, 2, p, "sync", "run", "--rejoin")
	fails(t, 7, p, "sync", "forget", a, "zzz")

	// Si falta la carpeta compartida no se toca nada.
	if err := os.Rename("nube", "otra"); err != nil {
		t.Fatal(err)
	}
	if r := fails(t, 8, p, "sync", "run", "--json"); !strings.Contains(r.out, `"error":"sync_folder"`) {
		t.Errorf("error = %q", r.out)
	}
	ok(t, p, "sync", "stop", a)
	fails(t, 7, p, "sync", "stop", a)
	ok(t, p, "verify", a)
}
