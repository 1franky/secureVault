package syncer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/replica"
	"github.com/1franky/secureVault/internal/vault"
)

// Device es un equipo de la carpeta compartida.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Self bool   `json:"self"`
	// Updated es su última publicación con cambios.
	Updated time.Time `json:"updated"`
	// State es "active", "retired", "forgotten" o "unreadable".
	State string `json:"state"`
}

// Status describe la sincronización de un Vault.
type Status struct {
	Devices []Device `json:"devices"`
	// Conflicts son las rutas de las versiones que esperan una decisión.
	Conflicts []string `json:"conflicts"`
	// Pending indica que el Vault cambió desde la última sincronización.
	Pending bool `json:"pending"`
}

// open prepara una operación que solo consulta lo que recuerda este equipo.
func (m *Manager) open(ctx context.Context, j Job, v *vault.Vault) (*run, func(), error) {
	unlock, err := m.lock(j)
	if err != nil {
		return nil, nil, err
	}
	r := &run{ctx: ctx, m: m, job: j, v: v, now: m.now().UTC()}
	if r.mem, err = m.load(j, v.Key()); err == nil && r.mem == nil {
		err = fmt.Errorf("aún no se ha sincronizado ninguna vez: %w", domain.ErrCopyIncomplete)
	}
	if err != nil {
		unlock()
		return nil, nil, err
	}
	return r, unlock, nil
}

// Status consulta los equipos y conflictos sin cambiar nada.
func (m *Manager) Status(ctx context.Context, j Job, v *vault.Vault) (Status, error) {
	r, unlock, err := m.open(ctx, j, v)
	if err != nil {
		return Status{}, err
	}
	defer unlock()
	s := Status{Devices: []Device{}, Conflicts: []string{}}
	state, err := decodeState(r.mem.Paths)
	if err != nil {
		return s, err
	}
	for _, item := range state.View() {
		if item.Conflict {
			s.Conflicts = append(s.Conflicts, item.Entry.Path)
		}
	}
	_, manifest, err := v.Snapshot()
	if err != nil {
		return s, err
	}
	s.Pending = manifest != r.mem.Manifest
	dirs, err := deviceDirs(j.Shared)
	if err != nil {
		return s, err
	}
	for _, d := range dirs {
		p, err := readPeer(d, v.Key(), v.ID())
		device := Device{ID: p.id, Name: p.name(), Self: p.id == r.mem.Device, Updated: p.doc.Updated, State: "active"}
		n, forgotten := r.mem.Forgotten[p.id]
		switch {
		case err != nil:
			device.State = "unreadable"
		case p.doc.Retired:
			device.State = "retired"
		case forgotten && p.doc.Number <= n:
			device.State = "forgotten"
		}
		s.Devices = append(s.Devices, device)
	}
	return s, nil
}

// Deleted devuelve los archivos sustituidos o eliminados que aún se pueden recuperar.
func (m *Manager) Deleted(ctx context.Context, j Job, v *vault.Vault) ([]replica.Removed, error) {
	r, unlock, err := m.open(ctx, j, v)
	if err != nil {
		return nil, err
	}
	defer unlock()
	state, err := decodeState(r.mem.Paths)
	if err != nil {
		return nil, err
	}
	var list []replica.Removed
	for _, v := range state.Recoverable() {
		if !v.At.Before(r.now.Add(-keepRemoved)) {
			list = append(list, v)
		}
	}
	return list, nil
}

// Forget hace que un equipo que ya no se usa deje de retener archivos eliminados. Si
// vuelve a sincronizar, se le tiene en cuenta otra vez. device es su identificador o
// las primeras letras.
func (m *Manager) Forget(ctx context.Context, j Job, v *vault.Vault, device string) (Device, error) {
	r, unlock, err := m.open(ctx, j, v)
	if err != nil {
		return Device{}, err
	}
	defer unlock()
	dirs, err := deviceDirs(j.Shared)
	if err != nil {
		return Device{}, err
	}
	var found []peer
	for _, d := range dirs {
		id := filepath.Base(d)
		if device == "" || !strings.HasPrefix(id, device) || id == r.mem.Device {
			continue
		}
		p, err := readPeer(d, v.Key(), v.ID())
		if err != nil {
			return Device{}, err
		}
		found = append(found, p)
	}
	if len(found) != 1 {
		return Device{}, fmt.Errorf("equipo %q: %w", device, fs.ErrNotExist)
	}
	if !r.owned() {
		return Device{}, fmt.Errorf("sincroniza antes de olvidar un equipo: %w", domain.ErrSyncFolder)
	}
	p := found[0]
	r.forget(p.id, p.doc.Number)
	return Device{ID: p.id, Name: p.name(), Updated: p.doc.Updated, State: "forgotten"}, r.publish(false)
}

// owned indica si lo publicado con la identidad de este equipo es suyo.
func (r *run) owned() bool {
	p, err := readPeer(filepath.Join(r.job.Shared, devicesDir, r.mem.Device), r.v.Key(), r.v.ID())
	return err == nil && !r.mem.Replaced && (p.sum == r.mem.Published || p.sum == r.mem.Publishing)
}

// Stop deja de sincronizar y conserva el Vault de este equipo. Avisa a los demás si la
// carpeta compartida está disponible. v puede ser nil si el Vault ya no existe.
func (m *Manager) Stop(ctx context.Context, j Job, v *vault.Vault) error {
	if v == nil {
		return m.remove(j)
	}
	r, unlock, err := m.open(ctx, j, v)
	if errors.Is(err, domain.ErrCopyIncomplete) {
		return m.remove(j)
	}
	if err != nil {
		return err
	}
	defer unlock()
	if r.owned() {
		if err := r.publish(true); err != nil {
			return err
		}
	}
	return m.remove(j)
}
