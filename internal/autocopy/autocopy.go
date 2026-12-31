// Package autocopy mantiene al día las copias de los Vaults que elige el usuario. Copia
// en un solo sentido, del equipo al destino, y nunca modifica el Vault original.
package autocopy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/1franky/secureVault/internal/cloud"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

// Key identifica una copia automática. Folder está vacío si el destino es Google Drive.
type Key struct {
	Vault  string `json:"vault"`
	Folder string `json:"folder"`
}

// Job es una copia automática configurada.
type Job struct {
	Key
	// Synced es la huella del Vault en la última copia, y Time su fecha.
	Synced string    `json:"synced"`
	Time   time.Time `json:"time"`
	// Pending es la huella de una copia empezada que no consta como terminada. Permite
	// reconocerla como propia si se interrumpió después de llegar al destino.
	Pending string `json:"pending,omitempty"`
}

// Manager guarda la configuración en un archivo, que comparten la aplicación y los
// comandos. No contiene secretos.
type Manager struct {
	path string
	mu   sync.Mutex
}

// New usa el archivo de configDir.
func New(configDir string) *Manager {
	return &Manager{path: filepath.Join(configDir, "autocopy.json")}
}

// lock reserva la configuración, también frente a otros procesos. En Windows no se puede
// leer un archivo mientras se reemplaza.
func (m *Manager) lock() (unlock func(), err error) {
	m.mu.Lock()
	for range 100 {
		var release func()
		release, err = vault.Lock(filepath.Join(filepath.Dir(m.path), "autocopy.lock"))
		if err == nil {
			return func() { release(); m.mu.Unlock() }, nil
		}
		if !errors.Is(err, domain.ErrVaultBusy) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	m.mu.Unlock()
	return nil, fmt.Errorf("abrir copias automáticas: %w", err)
}

// Jobs devuelve las copias configuradas.
func (m *Manager) Jobs() ([]Job, error) {
	if _, err := os.Stat(m.path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	unlock, err := m.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	return m.read()
}

func (m *Manager) read() ([]Job, error) {
	data, err := os.ReadFile(m.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("leer copias automáticas: %w", err)
	}
	var jobs []Job
	if err := json.Unmarshal(data, &jobs); err != nil {
		return nil, fmt.Errorf("leer copias automáticas de %s: %w", m.path, err)
	}
	return jobs, nil
}

func (m *Manager) change(fn func([]Job) []Job) error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	unlock, err := m.lock()
	if err != nil {
		return err
	}
	defer unlock()
	jobs, err := m.read()
	if err != nil {
		return err
	}
	data, err := json.Marshal(fn(jobs))
	if err != nil {
		return err
	}
	return files.Write(context.Background(), m.path, true, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// NewKey crea la clave de la copia de dir en folder, con rutas absolutas.
func NewKey(dir, folder string) (Key, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Key{}, err
	}
	if folder != "" {
		if folder, err = filepath.Abs(folder); err != nil {
			return Key{}, err
		}
	}
	return Key{dir, folder}, nil
}

// Enable activa una copia. No copia nada hasta que se llama a Run.
func (m *Manager) Enable(k Key) error {
	if _, err := vault.Mode(k.Vault); err != nil {
		return err
	}
	return m.change(func(jobs []Job) []Job {
		if slices.ContainsFunc(jobs, func(j Job) bool { return j.Key == k }) {
			return jobs
		}
		return append(jobs, Job{Key: k})
	})
}

// Disable desactiva una copia y conserva lo ya copiado.
func (m *Manager) Disable(k Key) error {
	found := false
	err := m.change(func(jobs []Job) []Job {
		return slices.DeleteFunc(jobs, func(j Job) bool {
			found = found || j.Key == k
			return j.Key == k
		})
	})
	if err == nil && !found {
		return fmt.Errorf("copia automática de %s: %w", k.Vault, fs.ErrNotExist)
	}
	return err
}

// Run pone al día una copia e indica si había algo que copiar. Si la copia tiene
// cambios que no hizo Run, devuelve ErrCopyConflict sin tocarla.
//
// Con check se consulta siempre el destino; sin él, solo cuando el Vault cambió.
func (m *Manager) Run(ctx context.Context, k Key, check bool) (copied bool, err error) {
	jobs, err := m.Jobs()
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(jobs, func(j Job) bool { return j.Key == k })
	if i < 0 {
		return false, fmt.Errorf("copia automática de %s: %w", k.Vault, fs.ErrNotExist)
	}
	job := jobs[i]
	local, err := vault.Fingerprint(k.Vault)
	if err != nil {
		return false, err
	}
	if !check && local == job.Synced && job.Pending == "" {
		return false, nil
	}
	store, err := cloud.Open(ctx, k.Folder)
	if err != nil {
		return false, err
	}
	name := filepath.Base(k.Vault)
	state, err := store.State(ctx, name)
	if err != nil {
		return false, err
	}
	own := state.Fingerprint != "" && (state.Fingerprint == job.Synced || state.Fingerprint == job.Pending)
	if state.Exists && state.Fingerprint != local && !own {
		return false, fmt.Errorf("%s: %w", name, domain.ErrCopyConflict)
	}
	if !state.Complete || state.Fingerprint != local {
		if err := m.update(k, func(j *Job) { j.Synced, j.Pending = state.Fingerprint, local }); err != nil {
			return false, err
		}
		if state.Exists {
			_, err = store.Refresh(ctx, k.Vault)
		} else {
			// Sin reemplazar: podría haber aparecido otra copia mientras tanto.
			_, err = store.Upload(ctx, k.Vault, false)
		}
		if err != nil {
			return false, err
		}
		// El Vault pudo cambiar antes de empezar a copiar: vale lo que quedó en el destino.
		if state, err = store.State(ctx, name); err != nil {
			return false, err
		}
		copied = true
	}
	if !copied && local == job.Synced && job.Pending == "" {
		return false, nil
	}
	return copied, m.update(k, func(j *Job) {
		j.Synced, j.Pending, j.Time = state.Fingerprint, "", time.Now().UTC().Truncate(time.Second)
	})
}

func (m *Manager) update(k Key, fn func(*Job)) error {
	return m.change(func(jobs []Job) []Job {
		for i := range jobs {
			if jobs[i].Key == k {
				fn(&jobs[i])
			}
		}
		return jobs
	})
}
