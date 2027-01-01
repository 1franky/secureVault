package syncer

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/replica"
	"github.com/1franky/secureVault/internal/vault"
)

const (
	// keepRemoved es cuánto se puede recuperar lo eliminado.
	keepRemoved = 30 * 24 * time.Hour
	maxHistory  = 1000
	// attempts limita las repeticiones si el Vault cambia mientras se sincroniza.
	attempts = 5
)

// Options modifica una sincronización.
type Options struct {
	// Confirm decide si se aplica una eliminación grande; si devuelve un error, no se
	// cambia nada. Si es nil, se aplica.
	Confirm func(Deletions) error
	// Rejoin reúne de nuevo un Vault repuesto desde una copia.
	Rejoin bool
	// KeepPassword hace que la contraseña de este equipo sea la de todos.
	KeepPassword bool
	// Recover es el objeto de un archivo eliminado que hay que recuperar.
	Recover string
}

// Deletions son los archivos que una sincronización eliminaría.
type Deletions struct {
	// Local se eliminaron en este equipo y desaparecerían de los demás. Received se
	// eliminaron en otro y desaparecerían de este.
	Local, Received int
}

// Report resume una sincronización.
type Report struct {
	// Sent y Received son los archivos copiados a la carpeta compartida y desde ella.
	Sent     int `json:"sent"`
	Received int `json:"received"`
	// Deleted son los archivos que desaparecieron de este equipo.
	Deleted   int      `json:"deleted"`
	Conflicts []string `json:"conflicts"`
	// Waiting son los equipos cuyos cambios aún no han llegado completos.
	Waiting []string `json:"waiting"`
	// Ignored son los equipos cuyo estado no se puede usar, con el motivo.
	Ignored []Ignored `json:"ignored"`
	// PasswordChanged indica que se recibió la contraseña de otro equipo.
	PasswordChanged bool `json:"password_changed"`
	// PasswordConflict indica que otro equipo cambió la contraseña a la vez.
	PasswordConflict bool `json:"password_conflict"`
	// NewIdentity indica que otro equipo usaba la identidad de este.
	NewIdentity bool `json:"new_identity"`
}

// Ignored es un equipo que no se pudo tener en cuenta.
type Ignored struct {
	Device string `json:"device"`
	Err    error  `json:"-"`
	Reason string `json:"reason"`
}

// peer es lo que publicó un equipo.
type peer struct {
	id    string
	doc   document
	state replica.State
	sum   string
}

func (p peer) name() string { return cmp.Or(p.doc.Name, p.id) }

// readPeer lee el estado publicado en dir. id es el Vault esperado, o "" si no se sabe.
func readPeer(dir string, key *crypto.Identity, id string) (peer, error) {
	p := peer{id: filepath.Base(dir)}
	f, err := files.Open(filepath.Join(dir, stateName))
	if err != nil {
		return p, fmt.Errorf("%w: %w", domain.ErrCopyIncomplete, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	if err != nil {
		return p, fmt.Errorf("%w: %w", domain.ErrCopyIncomplete, err)
	}
	p.sum = vault.Sum(data)
	if err := unseal(data, key, kindState, &p.doc); err != nil {
		p.doc = document{}
		return p, err
	}
	if p.doc.Device != p.id || !vault.IsID(p.doc.VaultID) || id != "" && p.doc.VaultID != id {
		return p, fmt.Errorf("el estado no corresponde a esta carpeta: %w", domain.ErrCorrupted)
	}
	p.state, err = decodeState(p.doc.Paths)
	p.doc.Paths = nil
	return p, err
}

// Run sincroniza un Vault abierto. Se puede repetir en cualquier momento: si se
// interrumpe, la siguiente vez continúa.
func (m *Manager) Run(ctx context.Context, j Job, v *vault.Vault, opt Options) (Report, error) {
	unlock, err := m.lock(j)
	if err != nil {
		return Report{}, err
	}
	defer unlock()
	for try := 1; ; try++ {
		r := &run{ctx: ctx, m: m, job: j, v: v, opt: opt, now: m.now().UTC()}
		err := r.do()
		if errors.Is(err, vault.ErrChanged) && try < attempts {
			continue
		}
		if err == nil {
			err = m.write(ctx, m.path(j.ID, ".done"), nil)
		}
		r.report.Conflicts = append([]string{}, r.report.Conflicts...)
		r.report.Waiting = append([]string{}, r.report.Waiting...)
		r.report.Ignored = append([]Ignored{}, r.report.Ignored...)
		return r.report, err
	}
}

type run struct {
	ctx    context.Context
	m      *Manager
	job    Job
	v      *vault.Vault
	opt    Options
	now    time.Time
	report Report

	mem    *memory
	shared map[string]int64 // Objetos de la carpeta compartida y su tamaño.
	peers  []peer
	// unknown indica que no se sabe qué necesita algún equipo: no se elimina nada.
	unknown bool
}

func (r *run) device() replica.Device { return replica.Device{ID: r.mem.Device, Name: r.mem.Name} }

func (r *run) save() error { return r.m.save(r.ctx, r.job, r.v.Key(), r.mem) }

func (r *run) do() error {
	local, manifest, err := r.v.Snapshot()
	if err != nil {
		return err
	}
	if r.mem, err = r.m.load(r.job, r.v.Key()); err != nil {
		return err
	}
	first := r.mem == nil
	if first {
		r.mem = &memory{VaultID: r.v.ID(), Device: vault.NewID(), Name: deviceName()}
	} else if r.mem.VaultID != r.v.ID() {
		return fmt.Errorf("%s ahora es otro Vault: %w", r.v.Dir(), domain.ErrSyncRestored)
	}
	r.settle(local, manifest)
	base, err := decodeState(r.mem.Paths)
	if err != nil {
		return fmt.Errorf("estado local de sincronización: %w", err)
	}
	restored := !first && manifest != r.mem.Manifest && r.wasRestored(base, local, manifest)
	if restored && !r.opt.Rejoin {
		return domain.ErrSyncRestored
	}
	if err := r.read(); err != nil {
		return err
	}

	var next replica.State
	compute := func(others []replica.State) replica.State {
		switch {
		case r.mem.Replaced && !restored:
			return replica.Rejoin(others, local, r.device(), true, r.now)
		case first || restored || r.opt.Rejoin:
			// Lo que este equipo ya sabía también cuenta, salvo que lo publicara otro.
			if !r.mem.Replaced {
				others = append([]replica.State{base}, others...)
			}
			return replica.Rejoin(others, local, r.device(), false, r.now)
		default:
			return replica.Sync(base, others, local, r.device(), r.now)
		}
	}
	next = compute(r.complete(base))
	if r.opt.Recover != "" {
		if next, err = r.recover(next); err != nil {
			return err
		}
	}
	entries := next.Entries()
	if err := r.confirm(base, local, entries, first || restored || r.opt.Rejoin || r.mem.Replaced); err != nil {
		return err
	}
	for _, item := range next.View() {
		if item.Conflict {
			r.report.Conflicts = append(r.report.Conflicts, item.Entry.Path)
		}
	}
	if err := r.upload(next); err != nil {
		return err
	}
	if err := r.download(entries); err != nil {
		return err
	}
	if err := r.apply(next, local, entries, manifest); err != nil {
		return err
	}
	if err := r.syncPassword(); err != nil {
		return err
	}
	if next, err = r.collect(next); err != nil {
		return err
	}
	r.mem.Paths = encodeState(next)
	return r.publish(false)
}

func deviceName() string {
	name, _ := os.Hostname()
	return cmp.Or(strings.TrimSuffix(name, ".local"), "otro equipo")
}

// settle resuelve una sincronización interrumpida mientras se reemplazaba el
// manifiesto: decide si llegó a cambiar.
func (r *run) settle(local []vault.Entry, manifest string) {
	p := r.mem.Pending
	if p == nil {
		return
	}
	r.mem.Pending = nil
	if manifest == r.mem.Manifest {
		return
	}
	if manifest != p.Manifest {
		// Además, el usuario cambió algo después. Lo delatan los objetos que solo están
		// en uno de los dos contenidos. En la duda se supone que no llegó a cambiar: lo
		// recibido se recibe otra vez, en lugar de darse por eliminado.
		next, err := decodeState(p.Paths)
		if err != nil {
			return
		}
		now, before, after := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, e := range local {
			now[e.Object] = true
		}
		for _, o := range p.Before {
			before[o] = true
		}
		for _, e := range next.Entries() {
			after[e.Object] = true
		}
		// only indica si hay objetos exclusivos de a y si alguno sigue en el Vault.
		only := func(a, b map[string]bool) (any, present bool) {
			for o := range a {
				if o != "" && !b[o] {
					any = true
					present = present || now[o]
				}
			}
			return any, present
		}
		received, arrived := only(after, before)
		_, kept := only(before, after)
		if received && !arrived || !received && kept {
			return
		}
	}
	r.mem.Paths, r.mem.Replaced = p.Paths, false
	r.remember(p.Manifest)
}

// remember anota el manifiesto que corresponde al estado.
func (r *run) remember(manifest string) {
	if r.mem.Manifest != "" && r.mem.Manifest != manifest {
		r.mem.History = append(r.mem.History, r.mem.Manifest)
		r.mem.History = r.mem.History[max(0, len(r.mem.History)-maxHistory):]
	}
	r.mem.Manifest = manifest
}

// wasRestored indica si el Vault se repuso desde una copia: tiene un manifiesto que ya
// se había visto o archivos que se habían retirado. Volver a añadir un archivo crea
// siempre un objeto nuevo.
func (r *run) wasRestored(base replica.State, local []vault.Entry, manifest string) bool {
	if slices.Contains(r.mem.History, manifest) {
		return true
	}
	removed := map[string]bool{}
	for _, v := range base.Recoverable() {
		removed[v.Entry.Object] = true
	}
	return slices.ContainsFunc(local, func(e vault.Entry) bool { return !e.IsDir() && removed[e.Object] })
}

// read lee la carpeta compartida. Si falta, se detiene: no significa que se haya
// eliminado nada.
func (r *run) read() error {
	dirs, err := deviceDirs(r.job.Shared)
	if err != nil {
		return err
	}
	list, err := os.ReadDir(filepath.Join(r.job.Shared, objectsDir))
	if err != nil {
		return fmt.Errorf("%s: %w: %w", r.job.Shared, domain.ErrSyncFolder, err)
	}
	if len(dirs) == 0 && r.mem.Published != "" {
		return fmt.Errorf("%s está vacía: %w", r.job.Shared, domain.ErrSyncFolder)
	}
	r.shared = map[string]int64{}
	for _, f := range list {
		id := strings.TrimSuffix(f.Name(), filepath.Ext(f.Name()))
		if !f.Type().IsRegular() || f.Name() != vault.ObjectName(id) || !vault.IsID(id) {
			continue
		}
		if info, err := f.Info(); err == nil {
			r.shared[id] = info.Size()
		}
	}
	if r.mem.Devices == nil {
		r.mem.Devices = map[string]uint64{}
	}
	foreign := false
	for _, d := range dirs {
		p, err := readPeer(d, r.v.Key(), r.v.ID())
		if p.id == r.mem.Device {
			if err != nil || p.sum == r.mem.Published || p.sum == r.mem.Publishing {
				continue // Es el propio; si está dañado, se vuelve a publicar.
			}
			foreign = true
		}
		switch {
		case errors.Is(err, domain.ErrCopyIncomplete):
			r.unknown = true
			r.report.Waiting = append(r.report.Waiting, p.name())
			continue
		case err == nil && p.doc.Number < r.mem.Devices[p.id]:
			err = fmt.Errorf("publicó antes un estado más reciente: %w", domain.ErrCopyConflict)
		}
		if err != nil {
			r.unknown = true
			r.report.Ignored = append(r.report.Ignored, Ignored{p.name(), err, err.Error()})
			continue
		}
		r.peers = append(r.peers, p)
	}
	if foreign {
		// Ese equipo conserva la identidad y este toma otra.
		r.report.NewIdentity, r.mem.Replaced = true, true
		r.mem.Device, r.mem.Number = vault.NewID(), 0
		r.mem.Published, r.mem.Publishing, r.mem.Payload = "", "", ""
	}
	return nil
}

// complete devuelve los estados cuyos archivos ya han llegado. Los demás esperan.
func (r *run) complete(base replica.State) []replica.State {
	var ready []replica.State
	known, objects := base, base.Objects()
	for _, p := range r.peers {
		merged := replica.Merge(known, p.state)
		after := merged.Objects()
		missing := false
		for o := range after {
			// Si ya faltaba antes, esperar a este equipo no lo arregla.
			if _, ok := r.shared[o]; !ok && !objects[o] && !r.v.HasObject(o) {
				missing = true
				break
			}
		}
		if missing {
			r.report.Waiting = append(r.report.Waiting, p.name())
			continue
		}
		known, objects = merged, after
		ready = append(ready, p.state)
		r.mem.Devices[p.id] = p.doc.Number
		for id, n := range p.doc.Forgotten {
			r.forget(id, n)
		}
	}
	return ready
}

func (r *run) forget(id string, number uint64) {
	if r.mem.Forgotten == nil {
		r.mem.Forgotten = map[string]uint64{}
	}
	r.mem.Forgotten[id] = max(r.mem.Forgotten[id], number)
}

func (r *run) recover(s replica.State) (replica.State, error) {
	for _, v := range s.Recoverable() {
		if v.Entry.Object == r.opt.Recover {
			return s.Recover(v, r.device()), nil
		}
	}
	return nil, fmt.Errorf("archivo eliminado %s: %w", r.opt.Recover, domain.ErrEntryNotFound)
}

func (r *run) confirm(base replica.State, local, next []vault.Entry, joined bool) error {
	var d Deletions
	var ask, massive bool
	if !joined {
		d.Local, massive = replica.Deletions(base.Entries(), local)
		ask = massive
	}
	d.Received, massive = replica.Deletions(local, next)
	r.report.Deleted = d.Received
	if (ask || massive) && r.opt.Confirm != nil {
		return r.opt.Confirm(d)
	}
	return nil
}

// upload copia a la carpeta compartida los objetos vigentes que le falten.
func (r *run) upload(next replica.State) error {
	for _, o := range slices.Sorted(maps.Keys(next.Objects())) {
		src := r.v.ObjectPath(o)
		info, err := os.Stat(src)
		if err != nil {
			continue // No es de este equipo.
		}
		if size, ok := r.shared[o]; ok && size == info.Size() {
			continue
		}
		if err := r.m.step(); err != nil {
			return err
		}
		dst := filepath.Join(r.job.Shared, objectsDir, vault.ObjectName(o))
		err = files.Process(r.ctx, src, dst, true, func(w io.Writer, in io.Reader) error {
			_, err := io.Copy(w, in)
			return err
		})
		if errors.Is(err, fs.ErrNotExist) && !r.v.HasObject(o) {
			return vault.ErrChanged
		}
		if err != nil {
			return fmt.Errorf("copiar a la carpeta compartida: %w", err)
		}
		r.shared[o] = info.Size()
		r.report.Sent++
	}
	return nil
}

// download trae al Vault los objetos que necesita. Aún no figuran en el manifiesto.
func (r *run) download(entries []vault.Entry) error {
	for _, e := range entries {
		if e.IsDir() || r.v.HasObject(e.Object) {
			continue
		}
		if _, ok := r.shared[e.Object]; !ok {
			return fmt.Errorf("falta el contenido de %q en la carpeta compartida: %w", e.Path, domain.ErrCopyIncomplete)
		}
		if err := r.m.step(); err != nil {
			return err
		}
		src := filepath.Join(r.job.Shared, objectsDir, vault.ObjectName(e.Object))
		if err := r.v.ImportObject(r.ctx, src, e); err != nil {
			return fmt.Errorf("carpeta compartida: %w", err)
		}
		r.report.Received++
	}
	return nil
}

// apply deja en el Vault el contenido nuevo. El estado se guarda antes, como
// pendiente, para reconocerlo si se interrumpe.
func (r *run) apply(next replica.State, local, entries []vault.Entry, manifest string) error {
	paths := encodeState(next)
	if !sameEntries(local, entries) {
		err := r.v.Replace(r.ctx, manifest, entries, func(sum string) error {
			p := &pending{Paths: paths, Manifest: sum}
			for _, e := range local {
				if !e.IsDir() {
					p.Before = append(p.Before, e.Object)
				}
			}
			r.mem.Pending = p
			manifest = sum
			if r.mem.Manifest == "" {
				r.mem.Manifest = "-" // Aún no hay un contenido anterior conocido.
			}
			if err := r.save(); err != nil {
				return err
			}
			return r.m.step()
		})
		if err != nil {
			return err
		}
		if err := r.m.step(); err != nil {
			return err
		}
	}
	r.mem.Pending, r.mem.Paths, r.mem.Replaced = nil, paths, false
	r.remember(manifest)
	return r.save()
}

// sameEntries compara dos contenidos sin tener en cuenta el orden.
func sameEntries(a, b []vault.Entry) bool {
	sorted := func(list []vault.Entry) []vault.Entry {
		return slices.SortedFunc(slices.Values(list), func(x, y vault.Entry) int { return strings.Compare(x.Path, y.Path) })
	}
	return slices.EqualFunc(sorted(a), sorted(b), func(x, y vault.Entry) bool {
		same := x.Modified.Equal(y.Modified)
		x.Modified, y.Modified = time.Time{}, time.Time{}
		return same && x == y
	})
}

// syncPassword adopta la contraseña de otro equipo si es posterior a la de este.
func (r *run) syncPassword() error {
	data, err := vault.PasswordKey(r.v.Dir())
	if err != nil || data == nil {
		return err
	}
	mine := &r.mem.Password
	local := vault.Sum(data)
	switch {
	case mine.Current == "" || local == mine.Current:
		mine.Current = local
	case !slices.Contains(mine.Seen, local):
		// Se cambió en este equipo.
		mine.Seen, mine.Current = append(mine.Seen, mine.Current), local
	default:
		// El Vault se repuso con una contraseña anterior: se recupera la última.
		if err := r.restorePassword(local); err != nil {
			return err
		}
	}
	for _, p := range r.peers {
		theirs := p.doc.Password
		switch {
		case theirs.Current == "":
			continue
		case slices.Contains(mine.Seen, theirs.Current):
			// Si cada uno eligió la suya, ninguna es posterior.
			r.report.PasswordConflict = r.report.PasswordConflict || slices.Contains(theirs.Seen, mine.Current)
			continue
		case theirs.Current == mine.Current:
		case slices.Contains(theirs.Seen, mine.Current):
			data, err := vault.PasswordKey(filepath.Join(r.job.Shared, devicesDir, p.id))
			if err != nil || vault.Sum(data) != theirs.Current {
				continue // Aún no ha llegado.
			}
			if err := r.v.SetPasswordKey(r.ctx, mine.Current, data); err != nil {
				return err
			}
			mine.Seen = append(mine.Seen, mine.Current)
			mine.Current = theirs.Current
			r.report.PasswordChanged = true
		case r.opt.KeepPassword:
			mine.Seen = append(mine.Seen, theirs.Current)
		default:
			r.report.PasswordConflict = true
			continue
		}
		mine.Seen = append(mine.Seen, theirs.Seen...)
		slices.Sort(mine.Seen)
		mine.Seen = slices.DeleteFunc(slices.Compact(mine.Seen), func(s string) bool { return s == mine.Current })
	}
	return nil
}

// restorePassword vuelve a poner la contraseña actual, que conserva algún equipo.
func (r *run) restorePassword(local string) error {
	dirs, err := deviceDirs(r.job.Shared)
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if data, err := vault.PasswordKey(d); err == nil && vault.Sum(data) == r.mem.Password.Current {
			r.report.PasswordChanged = true
			return r.v.SetPasswordKey(r.ctx, local, data)
		}
	}
	return fmt.Errorf("la contraseña actual del Vault aún no está en la carpeta compartida: %w", domain.ErrCopyIncomplete)
}

// collect elimina de la carpeta compartida lo que se retiró hace más de 30 días y
// ningún equipo necesita. Nunca toca un objeto que no conozca.
func (r *run) collect(s replica.State) (replica.State, error) {
	if r.unknown {
		return s, nil
	}
	limit := r.now.Add(-keepRemoved)
	needed := s.Objects()
	states := []replica.State{s}
	for _, p := range r.peers {
		// Un equipo que se fue o se olvidó ya no retiene archivos.
		if n, ok := r.mem.Forgotten[p.id]; p.doc.Retired || ok && p.doc.Number <= n {
			continue
		}
		maps.Copy(needed, p.state.Objects())
		states = append(states, p.state)
	}
	for _, state := range states {
		for _, rec := range state {
			for _, v := range rec.Removed {
				if !v.At.Before(limit) {
					needed[v.Entry.Object] = true
				}
			}
		}
	}
	var failed error
	s = s.Prune(func(v replica.Removed) bool {
		if needed[v.Entry.Object] || failed != nil {
			return false
		}
		if _, ok := r.shared[v.Entry.Object]; ok {
			err := os.Remove(filepath.Join(r.job.Shared, objectsDir, vault.ObjectName(v.Entry.Object)))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				failed = fmt.Errorf("limpiar carpeta compartida: %w", err)
				return false
			}
			delete(r.shared, v.Entry.Object)
		}
		return true
	})
	return s, failed
}

// publish escribe las claves y el estado de este equipo si cambiaron.
func (r *run) publish(retired bool) error {
	doc := document{
		Kind: kindState, Version: formatVersion, VaultID: r.mem.VaultID, Device: r.mem.Device, Name: r.mem.Name,
		Retired: retired, Password: r.mem.Password, Forgotten: r.mem.Forgotten, Paths: r.mem.Paths,
	}
	plain, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	payload := vault.Sum(plain)
	dir := filepath.Join(r.job.Shared, devicesDir, r.mem.Device)
	path := filepath.Join(dir, stateName)
	if _, err := os.Stat(path); err == nil && payload == r.mem.Payload {
		return r.save()
	}
	if err := r.v.CopyKeys(r.ctx, dir); err != nil {
		return err
	}
	r.mem.Number++
	doc.Number, doc.Updated = r.mem.Number, r.now.Truncate(time.Second)
	data, err := seal(doc, r.v.Key())
	if err != nil {
		return err
	}
	// Se anota antes de escribir, para reconocerlo como propio si se interrumpe.
	r.mem.Publishing = vault.Sum(data)
	if err := r.save(); err != nil {
		return err
	}
	if err := r.m.write(r.ctx, path, data); err != nil {
		return fmt.Errorf("publicar estado: %w", err)
	}
	r.mem.Published, r.mem.Publishing, r.mem.Payload = r.mem.Publishing, "", payload
	return r.save()
}
