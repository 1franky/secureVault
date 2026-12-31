package vault

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
)

var modified = time.Date(2020, 2, 3, 4, 5, 6, 0, time.UTC)

func TestMain(m *testing.M) {
	crypto.UseFastPasswordsInTests()
	os.Exit(m.Run())
}

func newIdentity(t *testing.T) *crypto.Identity {
	t.Helper()
	id, err := crypto.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newVault(t *testing.T) (*Vault, *crypto.Identity) {
	t.Helper()
	id := newIdentity(t)
	v, err := Create(t.Context(), filepath.Join(t.TempDir(), "v.svault"), domain.ModeIdentity, id.Recipient(), "")
	if err != nil {
		t.Fatal(err)
	}
	return v, id
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// newTree crea una carpeta con casos habituales y devuelve su ruta.
func newTree(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Mis Fotos ñ")
	writeFile(t, filepath.Join(root, "a.txt"), "contenido a")
	writeFile(t, filepath.Join(root, "copia de a.txt"), "contenido a")
	writeFile(t, filepath.Join(root, "vacío"), "")
	writeFile(t, filepath.Join(root, "sub", "profundo", "b.bin"), strings.Repeat("b\x00", 100_000))
	writeFile(t, filepath.Join(root, "programa"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(root, "programa"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "carpeta vacía"), 0o700); err != nil {
		t.Fatal(err)
	}
	var all []string
	_ = filepath.WalkDir(root, func(p string, _ fs.DirEntry, _ error) error { all = append(all, p); return nil })
	for _, p := range slices.Backward(all) {
		if err := os.Chtimes(p, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

type node struct {
	Content  string
	Dir      bool
	Exec     bool
	Modified time.Time
}

func snapshot(t *testing.T, root string) map[string]node {
	t.Helper()
	got := map[string]node{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		n := node{Dir: d.IsDir(), Modified: info.ModTime().UTC()}
		if !n.Dir {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			n.Content, n.Exec = string(b), info.Mode().Perm()&0o100 != 0
		}
		rel, err := filepath.Rel(root, p)
		got[filepath.ToSlash(rel)] = n
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func mustAdd(t *testing.T, v *Vault, source string) AddReport {
	t.Helper()
	r, err := v.Add(t.Context(), source, false)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func assertNoTemps(t *testing.T, dir string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(dir, ".securevault-*")); len(left) != 0 {
		t.Fatalf("quedaron temporales: %v", left)
	}
}

func countObjects(t *testing.T, v *Vault) int {
	t.Helper()
	list, err := os.ReadDir(filepath.Join(v.dir, objectsDir))
	if err != nil {
		t.Fatal(err)
	}
	return len(list)
}

func TestRoundTrip(t *testing.T) {
	src := newTree(t)
	before := snapshot(t, src)
	v, id := newVault(t)
	if r := mustAdd(t, v, src); r.Files != 5 || len(r.Skipped) != 0 {
		t.Fatalf("informe = %+v", r)
	}

	v, err := OpenWithIdentity(v.dir, id)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "salida")
	if err := v.Restore(t.Context(), dst); err != nil {
		t.Fatal(err)
	}
	if got := snapshot(t, filepath.Join(dst, filepath.Base(src))); !reflect.DeepEqual(got, before) {
		t.Fatalf("restaurado = %+v\nse esperaba %+v", got, before)
	}
	if after := snapshot(t, src); !reflect.DeepEqual(after, before) {
		t.Fatal("cambió la carpeta original")
	}
	assertNoTemps(t, filepath.Dir(dst))
}

func TestNamesAndContentAreHidden(t *testing.T) {
	v, _ := newVault(t)
	mustAdd(t, v, newTree(t))
	for p, n := range snapshot(t, v.dir) {
		for _, secret := range []string{"Fotos", "a.txt", "contenido a", "profundo"} {
			if strings.Contains(p, secret) || strings.Contains(n.Content, secret) {
				t.Errorf("%s expone %q", p, secret)
			}
		}
	}
}

func TestModesAndPasswordChange(t *testing.T) {
	id := newIdentity(t)
	dir := filepath.Join(t.TempDir(), "v.svault")
	v, err := Create(t.Context(), dir, domain.ModeBoth, id.Recipient(), "primera")
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "nota.txt")
	writeFile(t, src, "hola")
	mustAdd(t, v, src)
	objects := snapshot(t, filepath.Join(dir, objectsDir))

	if err := v.ChangePassword(t.Context(), "segunda"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(snapshot(t, filepath.Join(dir, objectsDir)), objects) {
		t.Fatal("cambiar la contraseña modificó los objetos")
	}
	if _, err := OpenWithPassword(dir, "primera"); !errors.Is(err, domain.ErrInvalidCredential) {
		t.Errorf("contraseña anterior: error = %v", err)
	}
	if err := v.ChangePassword(t.Context(), ""); err == nil {
		t.Error("se aceptó una contraseña vacía")
	}
	byPassword, errPassword := OpenWithPassword(dir, "segunda")
	byIdentity, errIdentity := OpenWithIdentity(dir, id)
	if errPassword != nil || errIdentity != nil {
		t.Fatalf("contraseña: %v, identidad: %v", errPassword, errIdentity)
	}
	for name, v := range map[string]*Vault{"contraseña": byPassword, "identidad": byIdentity} {
		if r, err := v.Verify(t.Context()); err != nil || r.Files != 1 || len(r.Damaged) != 0 {
			t.Errorf("%s: informe = %+v, error = %v", name, r, err)
		}
	}
}

func TestOpenErrors(t *testing.T) {
	v, id := newVault(t)
	if _, err := OpenWithIdentity(t.TempDir(), id); !errors.Is(err, domain.ErrNotVault) {
		t.Errorf("otro directorio: error = %v", err)
	}
	if _, err := OpenWithIdentity(v.dir, newIdentity(t)); !errors.Is(err, domain.ErrInvalidCredential) {
		t.Errorf("otra identidad: error = %v", err)
	}
	if _, err := OpenWithPassword(v.dir, "x"); !errors.Is(err, domain.ErrCredentialMismatch) {
		t.Errorf("Vault sin contraseña: error = %v", err)
	}
	if err := v.ChangePassword(t.Context(), "x"); !errors.Is(err, domain.ErrCredentialMismatch) {
		t.Errorf("cambiar contraseña inexistente: error = %v", err)
	}
	if _, err := Create(t.Context(), v.dir, domain.ModeIdentity, id.Recipient(), ""); !errors.Is(err, domain.ErrDestinationExists) {
		t.Errorf("crear sobre otro Vault: error = %v", err)
	}
	if _, err := OpenWithIdentity(v.dir, id); err != nil {
		t.Errorf("el Vault original quedó afectado: %v", err)
	}
}

func TestAddSkipsLinks(t *testing.T) {
	src := newTree(t)
	secret := filepath.Join(t.TempDir(), "externo.txt")
	writeFile(t, secret, "fuera de la carpeta")
	if err := os.Symlink(secret, filepath.Join(src, "enlace")); err != nil {
		t.Skipf("no se pueden crear enlaces: %v", err)
	}
	if err := os.Symlink(filepath.Dir(secret), filepath.Join(src, "enlace-dir")); err != nil {
		t.Fatal(err)
	}
	v, _ := newVault(t)
	r := mustAdd(t, v, src)
	name := filepath.Base(src)
	if want := []string{name + "/enlace", name + "/enlace-dir"}; !slices.Equal(r.Skipped, want) {
		t.Fatalf("omitidos = %v, se esperaba %v", r.Skipped, want)
	}
	for _, e := range v.Entries() {
		if strings.Contains(e.Path, "enlace") || strings.Contains(e.Path, "externo") {
			t.Fatalf("se guardó %s", e.Path)
		}
	}
}

func TestAddFailureLeavesVaultIntact(t *testing.T) {
	v, id := newVault(t)
	src := newTree(t)
	mustAdd(t, v, src)
	entries, objects := v.Entries(), countObjects(t, v)

	if _, err := v.Add(t.Context(), src, false); !errors.Is(err, domain.ErrEntryExists) {
		t.Errorf("repetido: error = %v", err)
	}
	if _, err := v.Add(t.Context(), filepath.Dir(v.dir), false); !errors.Is(err, domain.ErrVaultInSource) {
		t.Errorf("carpeta con el Vault: error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := v.Add(ctx, newTreeNamed(t, "otra"), false); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelado: error = %v", err)
	}

	// El manifiesto no se puede reemplazar después de cifrar los objetos.
	backup := filepath.Join(t.TempDir(), "m")
	if err := os.Rename(filepath.Join(v.dir, manifestName), backup); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Add(t.Context(), newTreeNamed(t, "otra"), false); err == nil {
		t.Error("se añadió sin manifiesto")
	}
	if err := os.Rename(backup, filepath.Join(v.dir, manifestName)); err != nil {
		t.Fatal(err)
	}

	again, err := OpenWithIdentity(v.dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Entries(), entries) || countObjects(t, v) != objects {
		t.Fatal("un fallo modificó el Vault")
	}
}

func TestReplace(t *testing.T) {
	v, id := newVault(t)
	src := newTreeNamed(t, "datos")
	mustAdd(t, v, src)
	mustAdd(t, v, newTreeNamed(t, "datos-2")) // Comparte prefijo, no carpeta.
	writeFile(t, filepath.Join(src, "x"), "nuevo")
	writeFile(t, filepath.Join(src, "y"), "añadido")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := v.Add(ctx, src, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelado: error = %v", err)
	}
	if r, err := v.Verify(t.Context()); err != nil || r.Files != 2 || r.Unreferenced != 0 {
		t.Fatalf("tras cancelar: informe = %+v, error = %v", r, err)
	}

	if _, err := v.Add(t.Context(), src, true); err != nil {
		t.Fatal(err)
	}
	v, err := OpenWithIdentity(v.dir, id)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "salida")
	if err := v.Restore(t.Context(), dst); err != nil {
		t.Fatal(err)
	}
	got := snapshot(t, dst)
	if got["datos/x"].Content != "nuevo" || got["datos/y"].Content != "añadido" || got["datos-2/x"].Content != "x" {
		t.Fatalf("restaurado = %+v", got)
	}
	if n := countObjects(t, v); n != 3 {
		t.Fatalf("hay %d objetos, se esperaban 3", n)
	}
}

func TestRemove(t *testing.T) {
	v, id := newVault(t)
	src := newTree(t)
	name := filepath.Base(src)
	mustAdd(t, v, src)
	if _, err := v.Remove(t.Context(), name+"/nada"); !errors.Is(err, domain.ErrEntryNotFound) {
		t.Errorf("inexistente: error = %v", err)
	}
	if n, err := v.Remove(t.Context(), name+"/a.txt"); err != nil || n != 1 {
		t.Fatalf("archivo: quitados = %d, error = %v", n, err)
	}
	if n, err := v.Remove(t.Context(), name+"/sub"); err != nil || n != 1 {
		t.Fatalf("carpeta: quitados = %d, error = %v", n, err)
	}
	v, err := OpenWithIdentity(v.dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := v.Verify(t.Context()); err != nil || r.Files != 3 || len(r.Damaged) != 0 || r.Unreferenced != 0 {
		t.Fatalf("informe = %+v, error = %v", r, err)
	}
	if _, err := v.Remove(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	if v, err = OpenWithIdentity(v.dir, id); err != nil || len(v.Entries()) != 0 || countObjects(t, v) != 0 {
		t.Fatalf("el Vault no quedó vacío: error = %v", err)
	}
}

func newTreeNamed(t *testing.T, name string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	writeFile(t, filepath.Join(root, "x"), "x")
	return root
}

// Un segundo proceso con el Vault ya abierto no debe borrar lo que añadió el primero.
func TestStaleHandleKeepsChanges(t *testing.T) {
	v1, id := newVault(t)
	v2, err := OpenWithIdentity(v1.dir, id)
	if err != nil {
		t.Fatal(err)
	}
	mustAdd(t, v1, newTreeNamed(t, "uno"))
	mustAdd(t, v2, newTreeNamed(t, "dos"))
	if n := len(v2.Entries()); n != 4 {
		t.Fatalf("hay %d entradas, se esperaban 4", n)
	}
}

func TestBusy(t *testing.T) {
	v, _ := newVault(t)
	unlock, err := lock(filepath.Join(v.dir, lockName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Add(t.Context(), newTreeNamed(t, "uno"), false); !errors.Is(err, domain.ErrVaultBusy) {
		t.Errorf("error = %v, se esperaba ErrVaultBusy", err)
	}
	unlock()
	mustAdd(t, v, newTreeNamed(t, "uno"))
}

func TestDamagedObjects(t *testing.T) {
	v, _ := newVault(t)
	root := filepath.Join(t.TempDir(), "d")
	for _, name := range []string{"alterado", "bien", "falta", "x1", "x2"} {
		writeFile(t, filepath.Join(root, name), "contenido de "+name)
	}
	mustAdd(t, v, root)
	object := map[string]string{}
	for _, e := range v.Entries() {
		if !e.IsDir() {
			object[e.Path] = objectPath(v.dir, e.Object)
		}
	}

	data, err := os.ReadFile(object["d/alterado"])
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	writeFile(t, object["d/alterado"], string(data))
	if err := os.Remove(object["d/falta"]); err != nil {
		t.Fatal(err)
	}
	// Dos objetos auténticos con los nombres intercambiados.
	tmp := object["d/x1"] + ".swap"
	for _, move := range [][2]string{{object["d/x1"], tmp}, {object["d/x2"], object["d/x1"]}, {tmp, object["d/x2"]}} {
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}

	r, err := v.Verify(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"d/alterado", "d/falta", "d/x1", "d/x2"}; !slices.Equal(r.Damaged, want) || r.Files != 1 {
		t.Fatalf("informe = %+v, se esperaba dañado %v", r, want)
	}
	dst := filepath.Join(t.TempDir(), "salida")
	if err := v.Restore(t.Context(), dst); !errors.Is(err, domain.ErrCorrupted) {
		t.Fatalf("restaurar: error = %v", err)
	}
	if _, err := os.Stat(dst); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("se publicó una restauración incompleta")
	}
	assertNoTemps(t, filepath.Dir(dst))
}

func TestRestoreDestination(t *testing.T) {
	v, _ := newVault(t)
	mustAdd(t, v, newTreeNamed(t, "uno"))
	dst := t.TempDir()
	writeFile(t, filepath.Join(dst, "previo"), "previo")
	if err := v.Restore(t.Context(), dst); !errors.Is(err, domain.ErrDestinationExists) {
		t.Errorf("destino existente: error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dst = filepath.Join(t.TempDir(), "x")
	if err := v.Restore(ctx, dst); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelado: error = %v", err)
	}
	if _, err := v.Verify(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("verificación cancelada: error = %v", err)
	}
	assertNoTemps(t, filepath.Dir(dst))
}

// writeRawManifest cifra un manifiesto arbitrario con la clave correcta, como
// podría hacer quien prepare un Vault malicioso.
func writeRawManifest(t *testing.T, v *Vault, json string) {
	t.Helper()
	var buf bytes.Buffer
	if err := crypto.EncryptToRecipient(&buf, strings.NewReader(json), v.key.Recipient()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v.dir, manifestName), buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMaliciousManifest(t *testing.T) {
	const id = "00112233445566778899aabbccddeeff"
	file := func(path, object string) string {
		return `{"path":"` + path + `","type":"file","modified":"2020-01-01T00:00:00Z","object":"` + object + `","size":1,"sha256":"` + id + id + `"}`
	}
	dir := func(path string) string {
		return `{"path":"` + path + `","type":"dir","modified":"2020-01-01T00:00:00Z"}`
	}
	body := func(version, entries string) string {
		return `{"version":` + version + `,"vault_id":"` + id + `","entries":[` + entries + `]}`
	}
	tests := []struct {
		name, json string
		want       error
	}{
		{"padre", body("1", file("../fuera", id)), domain.ErrUnsafePath},
		{"padre intermedio", body("1", dir("a")+","+file("a/../../fuera", id)), domain.ErrUnsafePath},
		{"absoluta", body("1", file("/etc/x", id)), domain.ErrUnsafePath},
		{"raíz", body("1", dir(".")), domain.ErrUnsafePath},
		{"vacía", body("1", file("", id)), domain.ErrUnsafePath},
		{"objeto con ruta", body("1", file("a", "../../x")), domain.ErrCorrupted},
		{"ruta repetida", body("1", dir("a")+","+dir("a")), domain.ErrCorrupted},
		{"objeto repetido", body("1", file("a", id)+","+file("b", id)), domain.ErrCorrupted},
		{"dentro de un archivo", body("1", file("a", id)+","+dir("a/b")), domain.ErrCorrupted},
		{"tipo desconocido", body("1", strings.Replace(dir("a"), `"dir"`, `"symlink"`, 1)), domain.ErrCorrupted},
		{"campo desconocido", body("1", strings.Replace(dir("a"), `{`, `{"extra":1,`, 1)), domain.ErrCorrupted},
		{"no es JSON", "hola", domain.ErrCorrupted},
		{"versión futura", `{"version":2,"nuevo":true}`, domain.ErrUnsupportedVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, user := newVault(t)
			writeRawManifest(t, v, tt.json)
			if _, err := OpenWithIdentity(v.dir, user); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, se esperaba %v", err, tt.want)
			}
		})
	}
}

// Estas rutas son válidas en Linux y macOS, pero en Windows cambiarían de destino.
func TestWindowsPaths(t *testing.T) {
	for _, p := range []string{`..\fuera`, `C:\x`, `C:x`, "NUL", "a:flujo"} {
		v, _ := newVault(t)
		v.manifest.Entries = []Entry{{Path: p, Type: typeDir, Modified: modified}}
		dst := filepath.Join(t.TempDir(), "salida")
		err := v.Restore(t.Context(), dst)
		if runtime.GOOS == "windows" {
			if !errors.Is(err, domain.ErrUnsafePath) {
				t.Errorf("%q: error = %v, se esperaba ErrUnsafePath", p, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", p, err)
		} else if _, err := os.Stat(filepath.Join(dst, p)); err != nil {
			t.Errorf("%q no quedó dentro del destino: %v", p, err)
		}
	}
}

func TestClean(t *testing.T) {
	v, _ := newVault(t)
	mustAdd(t, v, newTreeNamed(t, "uno"))
	objects := filepath.Join(v.dir, objectsDir)
	writeFile(t, filepath.Join(objects, newID()+objectExt), "resto")
	writeFile(t, filepath.Join(objects, ".securevault-1.tmp"), "resto")
	writeFile(t, filepath.Join(objects, "ajeno.txt"), "no tocar")

	if r, err := v.Verify(t.Context()); err != nil || r.Unreferenced != 2 {
		t.Fatalf("informe = %+v, error = %v", r, err)
	}
	if n, err := v.Clean(); err != nil || n != 2 {
		t.Fatalf("eliminados = %d, error = %v", n, err)
	}
	if n := countObjects(t, v); n != 2 {
		t.Fatalf("quedan %d archivos, se esperaban el objeto y el ajeno", n)
	}
	if r, err := v.Verify(t.Context()); err != nil || r.Files != 1 || r.Unreferenced != 0 {
		t.Fatalf("informe = %+v, error = %v", r, err)
	}
}

// TestKilledWhileAdding termina a la fuerza un proceso real a mitad de Add.
func TestKilledWhileAdding(t *testing.T) {
	if dir := os.Getenv("SV_TEST_VAULT"); dir != "" {
		secret, err := os.ReadFile(os.Getenv("SV_TEST_KEY"))
		if err != nil {
			t.Fatal(err)
		}
		id, err := crypto.ParseIdentity(string(secret))
		if err != nil {
			t.Fatal(err)
		}
		v, err := OpenWithIdentity(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		mustAdd(t, v, os.Getenv("SV_TEST_SOURCE"))
		return
	}

	v, id := newVault(t)
	mustAdd(t, v, newTreeNamed(t, "previo"))
	src := filepath.Join(t.TempDir(), "grande")
	for i := range 3000 {
		writeFile(t, filepath.Join(src, "f"+strings.Repeat("x", i%50), newID()), "dato")
	}
	keyFile := filepath.Join(t.TempDir(), "clave")
	writeFile(t, keyFile, id.Secret())

	cmd := exec.Command(os.Args[0], "-test.run=^TestKilledWhileAdding$")
	cmd.Env = append(os.Environ(), "SV_TEST_VAULT="+v.dir, "SV_TEST_KEY="+keyFile, "SV_TEST_SOURCE="+src)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); countObjects(t, v) < 10; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("el proceso no empezó a escribir")
		}
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("el proceso terminó antes de interrumpirlo: %v", err)
	}
	_ = cmd.Wait()

	v, err := OpenWithIdentity(v.dir, id)
	if err != nil {
		t.Fatalf("el Vault no se abre tras la interrupción: %v", err)
	}
	r, err := v.Verify(t.Context())
	if err != nil || r.Files != 1 || len(r.Damaged) != 0 || r.Unreferenced == 0 {
		t.Fatalf("informe = %+v, error = %v", r, err)
	}
	// El bloqueo del proceso terminado no impide seguir usando el Vault.
	mustAdd(t, v, newTreeNamed(t, "después"))
	if _, err := v.Clean(); err != nil {
		t.Fatal(err)
	}
	if r, err := v.Verify(t.Context()); err != nil || r.Files != 2 || r.Unreferenced != 0 {
		t.Fatalf("informe = %+v, error = %v", r, err)
	}
}
