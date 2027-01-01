// Package syncer sincroniza un Vault entre varios equipos mediante una carpeta
// compartida. Cada equipo escribe solo en su parte de la carpeta. El diseño está en
// docs/sincronizacion.md.
package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

// SharedExt es la extensión de las carpetas compartidas.
const SharedExt = ".svsync"

const (
	devicesDir = "devices"
	objectsDir = "objects"
	stateName  = "state.sv"
)

// Job es un Vault que se sincroniza. No contiene secretos.
type Job struct {
	ID     string `json:"id"`
	Vault  string `json:"vault"`
	Shared string `json:"shared"`
	// Time es la última sincronización terminada.
	Time time.Time `json:"-"`
}

// Manager guarda qué se sincroniza y lo que recuerda este equipo.
type Manager struct {
	dir string
	now func() time.Time
	// step permite a las pruebas interrumpir la sincronización en cualquier punto.
	step func() error
}

// New usa una subcarpeta de configDir.
func New(configDir string) *Manager {
	return &Manager{filepath.Join(configDir, "sync"), time.Now, func() error { return nil }}
}

func (m *Manager) path(id, ext string) string { return filepath.Join(m.dir, id+ext) }

// Jobs devuelve los Vaults que se sincronizan.
func (m *Manager) Jobs() ([]Job, error) {
	list, err := os.ReadDir(m.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("leer sincronizaciones: %w", err)
	}
	var jobs []Job
	for _, f := range list {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || !vault.IsID(id) {
			continue
		}
		// Este archivo no se reescribe: se puede leer sin bloquearlo.
		data, err := os.ReadFile(m.path(id, ".json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue // Se detuvo mientras se listaba.
		}
		var j Job
		if err == nil {
			err = json.Unmarshal(data, &j)
		}
		if err != nil || j.ID != id {
			return nil, fmt.Errorf("leer %s: %w", m.path(id, ".json"), errors.Join(err, domain.ErrCorrupted))
		}
		if info, err := os.Stat(m.path(id, ".done")); err == nil {
			j.Time = info.ModTime()
		}
		jobs = append(jobs, j)
	}
	return jobs, nil
}

// Find busca la sincronización del Vault de dir.
func (m *Manager) Find(dir string) (Job, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Job{}, err
	}
	jobs, err := m.Jobs()
	if err != nil {
		return Job{}, err
	}
	for _, j := range jobs {
		if samePath(j.Vault, dir) {
			return j, nil
		}
	}
	return Job{}, fmt.Errorf("sincronización de %s: %w", dir, fs.ErrNotExist)
}

// samePath indica si dos rutas son la misma carpeta, aunque se escriban distinto.
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

func (m *Manager) add(ctx context.Context, dir, shared string) (Job, error) {
	j := Job{ID: vault.NewID(), Vault: dir, Shared: shared}
	data, err := json.Marshal(j)
	if err != nil {
		return Job{}, err
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return Job{}, fmt.Errorf("guardar sincronización: %w", err)
	}
	return j, m.write(ctx, m.path(j.ID, ".json"), data)
}

// lock impide que dos procesos sincronicen el mismo Vault.
func (m *Manager) lock(j Job) (func(), error) {
	unlock, err := vault.Lock(m.path(j.ID, ".lock"))
	if err != nil {
		return nil, fmt.Errorf("sincronizar: %w", err)
	}
	return unlock, nil
}

// remove olvida la sincronización en este equipo. Se elimina primero lo que la activa.
func (m *Manager) remove(j Job) error {
	for _, ext := range []string{".json", ".sv", ".done"} {
		if err := os.Remove(m.path(j.ID, ext)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("detener sincronización: %w", err)
		}
	}
	return nil
}

func (m *Manager) load(j Job, key *crypto.Identity) (*memory, error) {
	data, err := os.ReadFile(m.path(j.ID, ".sv"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("leer estado local: %w", err)
	}
	var mem memory
	if err := unseal(data, key, kindMemory, &mem); err != nil {
		return nil, fmt.Errorf("estado local de sincronización: %w", err)
	}
	return &mem, nil
}

func (m *Manager) save(ctx context.Context, j Job, key *crypto.Identity, mem *memory) error {
	mem.Kind, mem.Version = kindMemory, formatVersion
	data, err := seal(mem, key)
	if err != nil {
		return err
	}
	return m.write(ctx, m.path(j.ID, ".sv"), data)
}

func (m *Manager) write(ctx context.Context, path string, data []byte) error {
	if err := m.step(); err != nil {
		return err
	}
	return files.Write(ctx, path, true, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// Start crea la carpeta compartida de un Vault dentro de folder y empieza a
// sincronizarlo. No sincroniza nada hasta que se llama a Run.
func (m *Manager) Start(ctx context.Context, dir, folder string) (Job, error) {
	dir, folder, err := m.prepare(dir, folder)
	if err != nil {
		return Job{}, err
	}
	if _, err := vault.Mode(dir); err != nil {
		return Job{}, err
	}
	// Solo un nivel: una ruta mal escrita no debe crear carpetas.
	if err := os.Mkdir(folder, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return Job{}, fmt.Errorf("crear carpeta compartida: %w", err)
	}
	shared := filepath.Join(folder, strings.TrimSuffix(filepath.Base(dir), filepath.Ext(dir))+SharedExt)
	err = files.WriteDir(ctx, shared, func(tmp string) error {
		for _, name := range []string{devicesDir, objectsDir} {
			if err := os.Mkdir(filepath.Join(tmp, name), 0o700); err != nil {
				return fmt.Errorf("crear carpeta compartida: %w", err)
			}
		}
		return nil
	})
	if errors.Is(err, domain.ErrDestinationExists) {
		// Un intento interrumpido deja la carpeta vacía: se puede aprovechar.
		if list, readErr := os.ReadDir(filepath.Join(shared, devicesDir)); readErr == nil && len(list) == 0 {
			err = nil
		}
	}
	if err != nil {
		return Job{}, err
	}
	return m.add(ctx, dir, shared)
}

// prepare devuelve rutas absolutas y rechaza las que no se pueden sincronizar.
func (m *Manager) prepare(dir, folder string) (absDir, absFolder string, err error) {
	if absDir, err = filepath.Abs(dir); err != nil {
		return "", "", err
	}
	if absFolder, err = filepath.Abs(folder); err != nil {
		return "", "", err
	}
	if inside(absFolder, absDir) {
		return "", "", fmt.Errorf("la carpeta compartida está dentro del Vault: %w", domain.ErrUnsafePath)
	}
	if _, err := m.Find(absDir); err == nil {
		return "", "", fmt.Errorf("%s: %w", absDir, domain.ErrSyncActive)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	return absDir, absFolder, nil
}

// inside indica si path es dir o está dentro.
func inside(path, dir string) bool {
	for ; ; path = filepath.Dir(path) {
		if samePath(path, dir) {
			return true
		}
		if path == filepath.Dir(path) {
			return false
		}
	}
}

// Shared busca la carpeta compartida llamada name dentro de folder. Admite el nombre
// sin la extensión.
func Shared(folder, name string) (string, error) {
	if filepath.Base(name) != name || !filepath.IsLocal(name) || name == "." {
		return "", fmt.Errorf("%q: %w", name, domain.ErrUnsafePath)
	}
	shared, err := filepath.Abs(filepath.Join(folder, strings.TrimSuffix(name, SharedExt)+SharedExt))
	if err != nil {
		return "", err
	}
	if _, err := deviceDirs(shared); err != nil {
		return "", err
	}
	return shared, nil
}

// deviceDirs devuelve las carpetas de los equipos.
func deviceDirs(shared string) ([]string, error) {
	list, err := os.ReadDir(filepath.Join(shared, devicesDir))
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", shared, domain.ErrSyncFolder, err)
	}
	var dirs []string
	for _, f := range list {
		if f.IsDir() && vault.IsID(f.Name()) {
			dirs = append(dirs, filepath.Join(shared, devicesDir, f.Name()))
		}
	}
	return dirs, nil
}

// SharedMode indica con qué credenciales se puede abrir una carpeta compartida.
func SharedMode(shared string) (domain.Mode, error) {
	dirs, err := deviceDirs(shared)
	if err != nil {
		return "", err
	}
	for _, d := range dirs {
		if mode, err := vault.KeysMode(d); err == nil {
			return mode, nil
		}
	}
	return "", fmt.Errorf("aún no han llegado las claves de ningún equipo: %w", domain.ErrCopyIncomplete)
}

// Join empieza a sincronizar en dir una carpeta compartida por otro equipo. Si dir no
// existe, crea un Vault vacío; si es una copia del mismo Vault, reúne su contenido.
// No sincroniza nada hasta que se llama a Run.
func (m *Manager) Join(ctx context.Context, shared, dir string, identity *crypto.Identity, password string) (Job, *vault.Vault, error) {
	dir, shared, err := m.prepare(dir, shared)
	if err != nil {
		return Job{}, nil, err
	}
	key, keysFrom, err := unlock(shared, identity, password)
	if err != nil {
		return Job{}, nil, err
	}
	var v *vault.Vault
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		id, err := vaultID(shared, key)
		if err != nil {
			return Job{}, nil, err
		}
		if v, err = vault.CreateWithKeys(ctx, dir, keysFrom, key, id); err != nil {
			return Job{}, nil, err
		}
	} else if err != nil {
		return Job{}, nil, err
	} else {
		if identity != nil {
			v, err = vault.OpenWithIdentity(dir, identity)
		} else {
			v, err = vault.OpenWithPassword(dir, password)
		}
		if err != nil {
			return Job{}, nil, err
		}
		if v.Key().Secret() != key.Secret() {
			return Job{}, nil, fmt.Errorf("%s es otro Vault: %w", dir, domain.ErrDestinationExists)
		}
	}
	j, err := m.add(ctx, dir, shared)
	return j, v, err
}

// unlock abre la clave del Vault con la copia protegida de cualquiera de los equipos:
// alguno puede conservar todavía otra contraseña.
func unlock(shared string, identity *crypto.Identity, password string) (key *crypto.Identity, keysFrom string, err error) {
	dirs, err := deviceDirs(shared)
	if err != nil {
		return nil, "", err
	}
	err = fmt.Errorf("aún no han llegado las claves de ningún equipo: %w", domain.ErrCopyIncomplete)
	for _, d := range dirs {
		if _, modeErr := vault.KeysMode(d); modeErr != nil {
			continue
		}
		if key, err = vault.UnlockKeys(d, identity, password); err == nil {
			return key, d, nil
		}
	}
	return nil, "", err
}

// vaultID obtiene el identificador del Vault del estado de cualquier equipo.
func vaultID(shared string, key *crypto.Identity) (string, error) {
	dirs, err := deviceDirs(shared)
	if err != nil {
		return "", err
	}
	err = domain.ErrCopyIncomplete
	for _, d := range dirs {
		var p peer
		if p, err = readPeer(d, key, ""); err == nil {
			return p.doc.VaultID, nil
		}
	}
	return "", fmt.Errorf("leer carpeta compartida: %w", err)
}
