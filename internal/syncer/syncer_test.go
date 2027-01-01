package syncer

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

var (
	trials = flag.Int("trials", 24, "ensayos de la simulación")
	seed   = flag.Uint64("seed", 1, "primera semilla de la simulación")
)

const password1, password2, password3 = "primera contraseña", "segunda contraseña", "tercera contraseña"

func TestMain(m *testing.M) {
	crypto.UseFastPasswordsInTests()
	files.SkipSyncInTests()
	flag.Parse()
	os.Exit(m.Run())
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// computer es un equipo con su Vault, su configuración y su copia de la carpeta
// compartida.
type computer struct {
	t      testing.TB
	dir    string
	cloud  string
	m      *Manager
	job    Job
	v      *vault.Vault
	folder string
}

func newComputer(t testing.TB, cloud string) *computer {
	dir := t.TempDir()
	return &computer{t: t, dir: dir, cloud: cloud, m: New(filepath.Join(dir, "config")), folder: filepath.Join(dir, "MisFotos.svault")}
}

// pair crea un Vault con x y lo comparte entre dos equipos.
func pair(t testing.TB) (a, b *computer) {
	t.Helper()
	cloud := filepath.Join(t.TempDir(), "nube")
	a, b = newComputer(t, cloud), newComputer(t, cloud)
	var err error
	a.v, err = vault.Create(t.Context(), a.folder, domain.ModePassword, nil, password1)
	must(t, err)
	a.add("x", "1")
	a.job, err = a.m.Start(t.Context(), a.folder, cloud)
	must(t, err)
	a.sync()
	b.join(password1)
	b.sync()
	return a, b
}

func (c *computer) join(password string) {
	c.t.Helper()
	shared, err := Shared(c.cloud, "MisFotos")
	must(c.t, err)
	c.job, c.v, err = c.m.Join(c.t.Context(), shared, c.folder, nil, password)
	must(c.t, err)
}

func (c *computer) run(opt Options) (Report, error) { return c.m.Run(c.t.Context(), c.job, c.v, opt) }

func (c *computer) sync() Report {
	c.t.Helper()
	r, err := c.run(Options{})
	must(c.t, err)
	if len(r.Ignored) > 0 {
		c.t.Fatalf("equipos ignorados: %v", r.Ignored)
	}
	return r
}

func (c *computer) add(name, content string) {
	c.t.Helper()
	src := filepath.Join(c.t.TempDir(), name)
	must(c.t, os.WriteFile(src, []byte(content), 0o600))
	_, err := c.v.Add(c.t.Context(), src, true)
	must(c.t, err)
}

func (c *computer) remove(name string) {
	c.t.Helper()
	_, err := c.v.Remove(c.t.Context(), name)
	must(c.t, err)
}

// contents descifra el Vault completo, abierto de nuevo.
func (c *computer) contents() []string {
	c.t.Helper()
	dst := filepath.Join(c.t.TempDir(), "salida")
	must(c.t, c.v.Restore(c.t.Context(), dst))
	list := []string{}
	must(c.t, filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dst, p)
		list = append(list, filepath.ToSlash(rel)+"="+string(data))
		return err
	}))
	return list
}

func (c *computer) want(contents ...string) {
	c.t.Helper()
	got := c.contents()
	slices.Sort(got)
	slices.Sort(contents)
	if !slices.Equal(got, contents) {
		c.t.Errorf("contiene %q; se esperaba %q", got, contents)
	}
}

func (c *computer) sharedObjects() int {
	list, err := os.ReadDir(filepath.Join(c.job.Shared, objectsDir))
	must(c.t, err)
	return len(list)
}

func TestTwoComputers(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	b.want("x=1")

	// Cada uno hace cambios distintos.
	a.add("y", "2")
	b.remove("x")
	a.sync()
	b.sync()
	if r := a.sync(); r.Deleted != 1 {
		t.Errorf("eliminados = %d", r.Deleted)
	}
	a.want("y=2")
	b.want("y=2")

	// Los dos cambian el mismo archivo.
	a.add("y", "de a")
	b.add("y", "de b")
	a.sync()
	if r := b.sync(); len(r.Conflicts) != 1 {
		t.Errorf("conflictos = %q", r.Conflicts)
	}
	a.sync()
	if got := a.contents(); len(got) != 2 || !slices.Equal(got, b.contents()) {
		t.Errorf("a = %q, b = %q", got, b.contents())
	}

	// Sin cambios no se vuelve a publicar.
	b.sync()
	a.sync()
	before, err := os.ReadDir(filepath.Join(a.job.Shared, devicesDir))
	must(t, err)
	sums := func() (out []string) {
		for _, d := range before {
			data, err := os.ReadFile(filepath.Join(a.job.Shared, devicesDir, d.Name(), stateName))
			must(t, err)
			out = append(out, vault.Sum(data))
		}
		return out
	}
	old := sums()
	a.sync()
	b.sync()
	if !slices.Equal(old, sums()) {
		t.Error("publica sin cambios")
	}
	s, err := a.m.Status(t.Context(), a.job, a.v)
	must(t, err)
	if len(s.Devices) != 2 || len(s.Conflicts) != 1 || s.Pending {
		t.Errorf("estado = %+v", s)
	}
	report, err := a.v.Verify(t.Context())
	must(t, err)
	if len(report.Damaged) > 0 || report.Unreferenced > 0 {
		t.Errorf("verificación = %+v", report)
	}
}

func TestStartAndJoinErrors(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	ctx := t.Context()
	if _, err := a.m.Start(ctx, a.folder, a.cloud); !errors.Is(err, domain.ErrSyncActive) {
		t.Errorf("ya activa: %v", err)
	}
	other := newComputer(t, a.cloud)
	var err error
	other.v, err = vault.Create(ctx, other.folder, domain.ModePassword, nil, password1)
	must(t, err)
	if _, err := other.m.Start(ctx, other.folder, a.cloud); !errors.Is(err, domain.ErrDestinationExists) {
		t.Errorf("carpeta compartida ocupada: %v", err)
	}
	if _, err := other.m.Start(ctx, other.folder, filepath.Join(other.folder, "objects")); !errors.Is(err, domain.ErrUnsafePath) {
		t.Errorf("dentro del Vault: %v", err)
	}
	if _, _, err := other.m.Join(ctx, a.job.Shared, other.folder, nil, password1); !errors.Is(err, domain.ErrDestinationExists) {
		t.Errorf("otro Vault: %v", err)
	}
	if _, _, err := other.m.Join(ctx, a.job.Shared, other.folder+"2", nil, password2); !errors.Is(err, domain.ErrInvalidCredential) {
		t.Errorf("contraseña incorrecta: %v", err)
	}
	if _, err := Shared(a.cloud, "nada"); !errors.Is(err, domain.ErrSyncFolder) {
		t.Errorf("no existe: %v", err)
	}
	if _, err := Shared(a.cloud, "../nube"); !errors.Is(err, domain.ErrUnsafePath) {
		t.Errorf("ruta no segura: %v", err)
	}
	b.want("x=1")
}

// Unirse con una copia del Vault reúne lo que difiere.
func TestJoinWithCopy(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	c := newComputer(t, a.cloud)
	must(t, os.CopyFS(c.folder, os.DirFS(a.folder)))
	a.add("x", "2")
	a.add("y", "nuevo")
	a.sync()
	v, err := vault.OpenWithPassword(c.folder, password1)
	must(t, err)
	c.v = v
	c.add("z", "de c")
	c.join(password1)
	if r := c.sync(); r.Deleted != 0 || len(r.Conflicts) != 1 {
		t.Errorf("informe = %+v", r)
	}
	if got := c.contents(); len(got) != 4 {
		t.Errorf("contiene %q", got)
	}
	a.sync()
	if got := c.contents(); !slices.Equal(got, a.contents()) {
		t.Errorf("a = %q, c = %q", a.contents(), got)
	}
}

func TestMissingFolder(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	moved := a.job.Shared + ".otro"
	must(t, os.Rename(a.job.Shared, moved))
	if _, err := a.run(Options{}); !errors.Is(err, domain.ErrSyncFolder) {
		t.Errorf("sin carpeta: %v", err)
	}
	for _, d := range []string{"", devicesDir, objectsDir} {
		must(t, os.Mkdir(filepath.Join(a.job.Shared, d), 0o700))
	}
	if _, err := a.run(Options{}); !errors.Is(err, domain.ErrSyncFolder) {
		t.Errorf("carpeta vacía: %v", err)
	}
	a.want("x=1")
}

// Lo que aún no ha llegado se espera; no se pierde ni se da por eliminado.
func TestWaiting(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	a.add("y", "2")
	a.sync()
	hide := func(path string) (restore func()) {
		must(t, os.Rename(path, path+".aparte"))
		return func() { must(t, os.Rename(path+".aparte", path)) }
	}
	var object string
	for _, e := range a.v.Entries() {
		if e.Path == "y" {
			object = filepath.Join(a.job.Shared, objectsDir, vault.ObjectName(e.Object))
		}
	}
	restore := hide(object)
	b.add("z", "3")
	if r := b.sync(); len(r.Waiting) != 1 {
		t.Errorf("espera a %q", r.Waiting)
	}
	b.want("x=1", "z=3")
	restore()
	a.sync()
	a.want("x=1", "y=2", "z=3")

	mem, err := a.m.load(a.job, a.v.Key())
	must(t, err)
	restore = hide(filepath.Join(a.job.Shared, devicesDir, mem.Device, stateName))
	if r := b.sync(); len(r.Waiting) != 1 {
		t.Errorf("sin estado espera a %q", r.Waiting)
	}
	restore()
	b.sync()
	b.want("x=1", "y=2", "z=3")
}

func TestDamagedAndOldStates(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	mem, err := a.m.load(a.job, a.v.Key())
	must(t, err)
	path := filepath.Join(a.job.Shared, devicesDir, mem.Device, stateName)
	old, err := os.ReadFile(path)
	must(t, err)
	a.add("y", "2")
	a.sync()
	b.sync()

	for name, tt := range map[string]struct {
		data []byte
		want error
	}{
		"dañado":  {[]byte("basura"), domain.ErrCorrupted},
		"antiguo": {old, domain.ErrCopyConflict},
	} {
		must(t, os.WriteFile(path, tt.data, 0o600))
		r, err := b.run(Options{})
		must(t, err)
		if len(r.Ignored) != 1 || !errors.Is(r.Ignored[0].Err, tt.want) {
			t.Errorf("%s: %+v", name, r.Ignored)
		}
		b.want("x=1", "y=2")
	}
}

func TestConfirmDeletions(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	a.add("y", "2")
	a.add("z", "3")
	a.sync()
	b.sync()
	no := errors.New("no")
	var asked Deletions
	refuse := Options{Confirm: func(d Deletions) error { asked = d; return no }}

	a.remove("x")
	if _, err := a.run(refuse); err != nil {
		t.Errorf("uno de tres: %v", err)
	}
	a.remove("y")
	a.remove("z")
	if _, err := a.run(refuse); !errors.Is(err, no) || asked.Local != 2 {
		t.Errorf("eliminación local: %v, %+v", err, asked)
	}
	b.sync()
	b.want("y=2", "z=3") // No se publicó.
	a.sync()
	if _, err := b.run(refuse); !errors.Is(err, no) || asked.Received != 2 {
		t.Errorf("eliminación recibida: %v, %+v", err, asked)
	}
	b.want("y=2", "z=3")
	b.sync()
	b.want()
}

func TestRecoverAndCollect(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	ctx := t.Context()
	a.add("y", "2")
	a.remove("x")
	a.sync()
	b.sync()
	list, err := b.m.Deleted(ctx, b.job, b.v)
	must(t, err)
	if len(list) != 1 || list[0].Entry.Path != "x" {
		t.Fatalf("eliminados = %+v", list)
	}
	if _, err := b.run(Options{Recover: "nada"}); !errors.Is(err, domain.ErrEntryNotFound) {
		t.Errorf("no existe: %v", err)
	}
	_, err = b.run(Options{Recover: list[0].Entry.Object})
	must(t, err)
	a.sync()
	a.want("x=1", "y=2")

	later := func(days int) func() time.Time {
		return func() time.Time { return time.Now().AddDate(0, 0, days) }
	}
	a.remove("x")
	a.sync()
	a.m.now = later(29)
	a.sync()
	if n := a.sharedObjects(); n != 2 {
		t.Errorf("a los 29 días hay %d objetos", n)
	}
	// El otro equipo aún no sabe que se eliminó: retiene el archivo.
	a.m.now = later(31)
	a.sync()
	if n := a.sharedObjects(); n != 2 {
		t.Errorf("un equipo sin conectar no retiene sus archivos: %d", n)
	}
	s, err := a.m.Status(ctx, a.job, a.v)
	must(t, err)
	for _, d := range s.Devices {
		if !d.Self {
			if _, err := a.m.Forget(ctx, a.job, a.v, d.ID[:8]); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.sync()
	if n := a.sharedObjects(); n != 1 {
		t.Errorf("tras olvidar el equipo hay %d objetos", n)
	}
	// Si vuelve, recibe la eliminación y no reaparece nada.
	b.sync()
	b.want("y=2")
	a.sync()
	a.want("y=2")
}

func TestPasswords(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	ctx := t.Context()
	opens := func(c *computer, password string) {
		t.Helper()
		if _, err := vault.OpenWithPassword(c.folder, password); err != nil {
			t.Errorf("no abre con %q: %v", password, err)
		}
	}
	must(t, a.v.ChangePassword(ctx, password2))
	a.sync()
	if r := b.sync(); !r.PasswordChanged {
		t.Error("no avisa del cambio")
	}
	opens(b, password2)
	if r := a.sync(); r.PasswordChanged || r.PasswordConflict {
		t.Errorf("informe = %+v", r)
	}

	// Los dos la cambian: cada uno conserva la suya hasta que se elige.
	must(t, a.v.ChangePassword(ctx, password1))
	must(t, b.v.ChangePassword(ctx, password3))
	a.sync()
	if r := b.sync(); !r.PasswordConflict {
		t.Error("no avisa del conflicto")
	}
	if r := a.sync(); !r.PasswordConflict {
		t.Error("no avisa del conflicto en el otro equipo")
	}
	opens(a, password1)
	opens(b, password3)
	_, err := b.run(Options{KeepPassword: true})
	must(t, err)
	if r := a.sync(); !r.PasswordChanged {
		t.Error("no adopta la elegida")
	}
	opens(a, password3)

	// Si los dos eligen la suya sin saberlo, ninguno la cambia por la del otro.
	must(t, a.v.ChangePassword(ctx, password1))
	must(t, b.v.ChangePassword(ctx, password2))
	a.sync()
	b.sync()
	own := filepath.Join(b.dir, "nube.svsync")
	must(t, os.CopyFS(own, os.DirFS(b.job.Shared)))
	b.job.Shared = own
	for _, c := range []*computer{a, b} {
		if _, err := c.run(Options{KeepPassword: true}); err != nil {
			t.Fatal(err)
		}
	}
	deliver(t, nil, a, b, true)
	deliver(t, nil, b, a, true)
	for _, c := range []*computer{a, b} {
		if r := c.sync(); !r.PasswordConflict || r.PasswordChanged {
			t.Errorf("no avisa de que sigue el conflicto: %+v", r)
		}
	}
	opens(a, password1)
	opens(b, password2)
}

// Reponer el Vault desde una copia no elimina lo que se añadió después.
func TestRestoredVault(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	copied := filepath.Join(t.TempDir(), "copia")
	must(t, os.CopyFS(copied, os.DirFS(a.folder)))
	must(t, a.v.ChangePassword(t.Context(), password2))
	a.add("x", "2")
	a.add("y", "3")
	a.sync()
	a.sync()

	must(t, os.RemoveAll(a.folder))
	must(t, os.CopyFS(a.folder, os.DirFS(copied)))
	var err error
	a.v, err = vault.OpenWithPassword(a.folder, password1)
	must(t, err)
	if _, err := a.run(Options{}); !errors.Is(err, domain.ErrSyncRestored) {
		t.Fatalf("no lo detecta: %v", err)
	}
	// Tampoco si se cambió después de reponerlo.
	a.add("z", "4")
	if _, err := a.run(Options{}); !errors.Is(err, domain.ErrSyncRestored) {
		t.Fatalf("no lo detecta con cambios: %v", err)
	}
	r, err := a.run(Options{Rejoin: true})
	must(t, err)
	if r.Deleted != 0 || len(r.Conflicts) != 1 || !r.PasswordChanged {
		t.Errorf("informe = %+v", r)
	}
	if got := a.contents(); len(got) != 4 {
		t.Errorf("contiene %q", got)
	}
	if _, err := vault.OpenWithPassword(a.folder, password2); err != nil {
		t.Errorf("vuelve la contraseña anterior: %v", err)
	}
	b.sync()
	if got := b.contents(); !slices.Equal(got, a.contents()) {
		t.Errorf("a = %q, b = %q", a.contents(), got)
	}
}

// Aunque a la copia solo le falten archivos, también se detecta.
func TestRestoredVaultWithoutChanges(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	copied := filepath.Join(t.TempDir(), "copia")
	must(t, os.CopyFS(copied, os.DirFS(a.folder)))
	a.add("y", "2")
	a.sync()
	must(t, os.RemoveAll(a.folder))
	must(t, os.CopyFS(a.folder, os.DirFS(copied)))
	if _, err := a.run(Options{}); !errors.Is(err, domain.ErrSyncRestored) {
		t.Fatalf("no lo detecta: %v", err)
	}
	_, err := a.run(Options{Rejoin: true})
	must(t, err)
	a.want("x=1", "y=2")
}

// Un equipo completo vuelve a un respaldo: lo eliminado y sustituido no reaparece.
func TestRestoredComputer(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	a.add("y", "2")
	a.sync()
	copied := filepath.Join(t.TempDir(), "respaldo")
	must(t, os.CopyFS(copied, os.DirFS(a.dir)))
	a.add("x", "nuevo")
	a.remove("y")
	a.add("z", "3")
	a.sync()

	must(t, os.RemoveAll(a.dir))
	must(t, os.CopyFS(a.dir, os.DirFS(copied)))
	a.add("w", "tras el respaldo")
	r := a.sync()
	if !r.NewIdentity || len(r.Conflicts) != 0 {
		t.Errorf("informe = %+v", r)
	}
	a.want("x=nuevo", "z=3", "w=tras el respaldo")
	b.sync()
	b.want("x=nuevo", "z=3", "w=tras el respaldo")
}

// El usuario cambia el Vault mientras se sincroniza.
func TestChangedWhileSyncing(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	a.add("y", "2")
	a.sync()
	once := false
	b.m.step = func() error {
		if !once {
			once = true
			b.add("z", "3")
		}
		return nil
	}
	b.sync()
	b.want("x=1", "y=2", "z=3")
	a.sync()
	a.want("x=1", "y=2", "z=3")
}

// Tras un corte, lo recibido no pasa por un cambio propio aunque su autor lo elimine.
func TestInterruptedThenDeleted(t *testing.T) {
	t.Parallel()
	for n := 1; n <= 12; n++ {
		for _, edit := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d %v", n, edit), func(t *testing.T) {
				t.Parallel()
				a, b := pair(t)
				a.add("y", "2")
				a.sync()
				_ = b.crash(n)
				want := []string{"x=1"}
				if edit {
					b.add("z", "3")
					want = append(want, "z=3")
				}
				a.remove("y")
				a.sync()
				b.sync()
				b.want(want...)
			})
		}
	}
}

// Si no se sabe qué necesita un equipo, no se elimina nada de la carpeta compartida.
func TestCollectWithUnknownState(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	a.remove("x")
	a.sync()
	mem, err := b.m.load(b.job, b.v.Key())
	must(t, err)
	path := filepath.Join(a.job.Shared, devicesDir, mem.Device, stateName)
	must(t, os.Rename(path, path+".aparte"))
	a.m.now = func() time.Time { return time.Now().AddDate(0, 0, 31) }
	a.sync()
	if n := a.sharedObjects(); n != 1 {
		t.Errorf("quedan %d objetos", n)
	}
}

// cloneOf devuelve otro equipo con los mismos archivos e identidad que a.
func cloneOf(t *testing.T, a *computer) *computer {
	t.Helper()
	clone := newComputer(t, a.cloud)
	must(t, os.CopyFS(clone.dir, os.DirFS(a.dir)))
	v, err := vault.OpenWithPassword(clone.folder, password1)
	must(t, err)
	clone.v, clone.job = v, a.job
	clone.job.Vault = clone.folder
	return clone
}

// Los dos publican con la misma identidad antes de que la nube los reúna.
func TestClonesPublishAtOnce(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	clone := cloneOf(t, a)
	clone.job.Shared = filepath.Join(clone.dir, "nube.svsync")
	must(t, os.CopyFS(clone.job.Shared, os.DirFS(a.job.Shared)))
	a.add("x", "de a")
	clone.add("x", "del clon")
	a.sync()
	clone.sync()
	deliver(t, nil, a, clone, true) // El servicio se queda con el estado de a.
	if r := clone.sync(); !r.NewIdentity || len(r.Conflicts) != 1 {
		t.Errorf("informe = %+v", r)
	}
	deliver(t, nil, clone, a, true)
	a.sync()
	b.sync()
	for _, c := range []*computer{a, b, clone} {
		if got := c.contents(); len(got) != 2 {
			t.Errorf("contiene %q", got)
		}
	}
}

// Dos equipos clonados cambian a la vez el mismo archivo.
func TestClonedComputer(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	clone := cloneOf(t, a)

	a.add("x", "de a")
	clone.add("x", "del clon")
	a.sync()
	if r := clone.sync(); !r.NewIdentity {
		t.Error("no toma una identidad nueva")
	}
	if r := a.sync(); r.NewIdentity {
		t.Error("el original también cambia de identidad")
	}
	b.sync()
	clone.sync()
	got := b.contents()
	all := strings.Join(got, "|")
	if !strings.Contains(all, "=de a") || !strings.Contains(all, "=del clon") {
		t.Errorf("se pierde un cambio: %q", got)
	}
	if !slices.Equal(got, a.contents()) || !slices.Equal(got, clone.contents()) {
		t.Errorf("no coinciden: %q, %q, %q", got, a.contents(), clone.contents())
	}
}

func TestStop(t *testing.T) {
	t.Parallel()
	a, b := pair(t)
	ctx := t.Context()
	must(t, b.m.Stop(ctx, b.job, b.v))
	b.want("x=1")
	if jobs, err := b.m.Jobs(); err != nil || len(jobs) != 0 {
		t.Errorf("siguen %v, %v", jobs, err)
	}
	s, err := a.m.Status(ctx, a.job, a.v)
	must(t, err)
	states := []string{s.Devices[0].State, s.Devices[1].State}
	slices.Sort(states)
	if !slices.Equal(states, []string{"active", "retired"}) {
		t.Errorf("equipos = %+v", s.Devices)
	}
	b.join(password1) // Se puede volver a unir con el mismo Vault.
	if r := b.sync(); len(r.Conflicts) != 0 {
		t.Errorf("conflictos = %q", r.Conflicts)
	}
	b.want("x=1")
	must(t, os.RemoveAll(a.job.Shared))
	must(t, a.m.Stop(ctx, a.job, a.v))
}

// La carpeta compartida no muestra nombres de archivos ni de equipos.
func TestNothingInClear(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	a.add("secreto.txt", "contenido secreto")
	a.sync()
	for _, dir := range []string{a.job.Shared, filepath.Join(a.dir, "config")} {
		must(t, filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			for _, s := range []string{"secreto", deviceName(), "AGE-SECRET-KEY"} {
				if strings.Contains(p, s) && s == "secreto" || strings.Contains(string(data), s) {
					t.Errorf("%s contiene %q", p, s)
				}
			}
			return err
		}))
	}
}

func TestDecodeStateRejects(t *testing.T) {
	t.Parallel()
	id, sum := strings.Repeat("a", 32), strings.Repeat("b", 64)
	entry := vault.Entry{Path: "x", Type: "file", Object: id, SHA256: sum}
	good := func() pathRecord {
		return pathRecord{Path: "x", Seen: map[string]uint64{id: 1}, Live: []versionRecord{{Device: id, N: 1, Entry: entry}}}
	}
	if _, err := decodeState([]pathRecord{good()}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for name, change := range map[string]func(*pathRecord){
		"ruta no segura":          func(r *pathRecord) { r.Path = "../x"; r.Live[0].Entry.Path = "../x" },
		"ruta distinta":           func(r *pathRecord) { r.Path = "y" },
		"versión sin ver":         func(r *pathRecord) { r.Live[0].N = 2 },
		"equipo no válido":        func(r *pathRecord) { r.Seen["x"] = 1 },
		"contador enorme":         func(r *pathRecord) { r.Seen[id] = 1 << 60 },
		"objeto no válido":        func(r *pathRecord) { r.Live[0].Entry.Object = "../../x" },
		"versión repetida":        func(r *pathRecord) { r.Live = append(r.Live, r.Live[0]) },
		"vigente y retirada":      func(r *pathRecord) { v := r.Live[0]; v.At = &now; r.Removed = []versionRecord{v} },
		"retirada sin su fecha":   func(r *pathRecord) { r.Removed, r.Live = r.Live, nil },
		"vigente con una fecha":   func(r *pathRecord) { r.Live[0].At = &now },
		"tipo de entrada extraño": func(r *pathRecord) { r.Live[0].Entry.Type = "enlace" },
	} {
		r := good()
		change(&r)
		if _, err := decodeState([]pathRecord{r}); !errors.Is(err, domain.ErrCorrupted) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := decodeState([]pathRecord{good(), good()}); err == nil {
		t.Error("acepta rutas repetidas")
	}
}

var errCrash = errors.New("corte")

// crash sincroniza hasta el paso n y corta ahí. Después abre el Vault de nuevo.
func (c *computer) crash(n int) error {
	c.t.Helper()
	m := *c.m
	count := 0
	m.step = func() error {
		if count++; count == n {
			return errCrash
		}
		return nil
	}
	_, err := m.Run(c.t.Context(), c.job, c.v, Options{})
	if err != nil && !errors.Is(err, errCrash) {
		c.t.Fatalf("paso %d: %v", n, err)
	}
	var openErr error
	c.v, openErr = vault.OpenWithPassword(c.folder, password1)
	must(c.t, openErr)
	return err
}

// TestInterrupted corta en cada paso una sincronización que envía, recibe, elimina y
// encuentra un conflicto. Después, el usuario cambia algo más antes de repetirla.
func TestInterrupted(t *testing.T) {
	const steps = 16 // Más de los que hay: los últimos no llegan a cortar nada.
	for _, edit := range []bool{false, true} {
		for n := 1; n <= steps; n++ {
			t.Run(fmt.Sprintf("%d %v", n, edit), func(t *testing.T) {
				t.Parallel()
				a, b := pair(t)
				a.add("y", "1")
				a.add("w", "1")
				a.sync()
				b.sync()
				a.add("y", "de a")
				a.add("nuevo a", "1")
				a.remove("x")
				a.sync()
				b.add("y", "de b")
				b.add("nuevo b", "1")
				b.remove("w")

				if err := b.crash(n); err == nil && n < 10 || err != nil && n == steps {
					t.Errorf("número de pasos inesperado: %v", err)
				}
				if edit {
					b.add("después", "1")
					b.remove("nuevo b")
				}
				b.sync()
				a.sync()
				got := b.contents()
				all := strings.Join(got, "|")
				if len(got) != 4 || !slices.Equal(got, a.contents()) || !strings.Contains(all, "=de a") || !strings.Contains(all, "=de b") {
					t.Errorf("a = %q, b = %q", a.contents(), got)
				}
			})
		}
	}
}

// TestSimulation usa Vaults reales en varios equipos, cada uno con su copia de la
// carpeta compartida, que se actualiza a medias y en cualquier orden. Las
// sincronizaciones se cortan al azar.
func TestSimulation(t *testing.T) {
	for i := range *trials {
		n := *seed + uint64(i)
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			simulate(t, rand.New(rand.NewPCG(n, 0)))
		})
	}
}

// deliver lleva a la carpeta de to archivos que escribió from. Con all, todos.
func deliver(t testing.TB, r *rand.Rand, from, to *computer, all bool) {
	t.Helper()
	var list []string
	must(t, filepath.WalkDir(from.job.Shared, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel, _ := filepath.Rel(from.job.Shared, p)
			list = append(list, rel)
		}
		return err
	}))
	mem, err := from.m.load(from.job, from.v.Key())
	must(t, err)
	if mem == nil {
		return
	}
	for _, rel := range list {
		// Cada equipo solo escribe en su carpeta: lo demás ya lo entrega su autor.
		if strings.HasPrefix(rel, devicesDir) && !strings.Contains(rel, mem.Device) || !all && r.IntN(3) == 0 {
			continue
		}
		data, err := os.ReadFile(filepath.Join(from.job.Shared, rel))
		must(t, err)
		dst := filepath.Join(to.job.Shared, rel)
		must(t, os.MkdirAll(filepath.Dir(dst), 0o700))
		must(t, os.WriteFile(dst, data, 0o600))
	}
}

func simulate(t *testing.T, r *rand.Rand) {
	var list []*computer
	a, b := pair(t)
	list = append(list, a, b)
	if r.IntN(2) == 0 {
		c := newComputer(t, a.cloud)
		c.join(password1)
		c.sync()
		list = append(list, c)
	}
	// A partir de aquí, cada equipo tiene su propia copia de la carpeta.
	for _, c := range list {
		own := filepath.Join(c.dir, "nube.svsync")
		must(t, os.CopyFS(own, os.DirFS(a.job.Shared)))
		c.job.Shared = own
	}
	content, made, gone := 1, map[string]bool{"1": true}, map[string]bool{}
	read := func(c *computer, name string) string {
		for _, line := range c.contents() {
			if v, ok := strings.CutPrefix(line, name+"="); ok {
				return v
			}
		}
		return ""
	}
	for range 12 + r.IntN(12) {
		c := list[r.IntN(len(list))]
		switch k := r.IntN(10); {
		case k < 4: // Añade, sustituye o elimina.
			name := []string{"x", "y", "z"}[r.IntN(3)]
			if entries := c.v.Entries(); len(entries) > 0 && r.IntN(2) == 0 {
				name = entries[r.IntN(len(entries))].Path
			}
			old := read(c, name)
			if old != "" {
				gone[old] = true
			}
			if old != "" && r.IntN(3) == 0 {
				c.remove(name)
				continue
			}
			content++
			c.add(name, fmt.Sprint(content))
			made[fmt.Sprint(content)] = true
		case k < 6:
			if to := list[r.IntN(len(list))]; to != c {
				deliver(t, r, c, to, false)
			}
		default:
			n := 0 // Sin corte.
			if r.IntN(3) == 0 {
				n = 1 + r.IntN(12)
			}
			_ = c.crash(n)
		}
	}
	for range 3 {
		for _, c := range list {
			c.sync()
			for _, to := range list {
				if to != c {
					deliver(t, r, c, to, true)
				}
			}
		}
	}
	want := a.contents()
	for _, c := range list[1:] {
		if got := c.contents(); !slices.Equal(got, want) {
			t.Errorf("no coinciden: %q y %q", want, got)
		}
	}
	have := map[string]bool{}
	for _, line := range want {
		_, v, _ := strings.Cut(line, "=")
		have[v] = true
	}
	for v := range made {
		if have[v] == gone[v] {
			t.Errorf("contenido %s: eliminado %v, presente %v; queda %q", v, gone[v], have[v], want)
		}
	}
}

func TestCanceled(t *testing.T) {
	t.Parallel()
	a, _ := pair(t)
	a.add("y", "2")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.m.Run(ctx, a.job, a.v, Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v", err)
	}
	a.sync()
	a.want("x=1", "y=2")
}
