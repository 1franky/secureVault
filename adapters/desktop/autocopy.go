package desktop

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/1franky/secureVault/internal/application"
	"github.com/1franky/secureVault/internal/autocopy"
	"github.com/1franky/secureVault/internal/domain"
)

// EventAutoCopy avisa de que cambió el estado de alguna copia automática.
const EventAutoCopy = "auto-copy"

// Esperas de la copia automática. Son variables solo para las pruebas.
var (
	copyDelay  = 5 * time.Second // Tras un cambio, por si llegan más.
	copyRetry  = 5 * time.Minute // Tras un fallo.
	copyPeriod = 10 * time.Minute
)

// Estados de una copia automática.
const (
	copyPending  = "pending"
	copyRunning  = "copying"
	copyDone     = "ok"
	copyConflict = "conflict"
	copyFailed   = "error"
)

// AutoCopy es una copia automática y su estado.
type AutoCopy struct {
	Vault  string `json:"vault"`
	Name   string `json:"name"`
	Folder string `json:"folder"` // Vacío si es Google Drive.
	State  string `json:"state"`  // pending, copying, ok, conflict o error.
	// Code y Message explican el estado error, como en MarshalError.
	Code    string     `json:"code"`
	Message string     `json:"message"`
	Time    *time.Time `json:"time"` // De la última copia; nulo si no hay ninguna.
}

type copyState struct {
	state, code, message string
	due                  time.Time
	check                bool // Consultar el destino aunque el Vault no haya cambiado.
}

// copier ejecuta las copias automáticas de una en una. Las operaciones del usuario
// tienen prioridad: interrumpen la copia en curso, que se retoma después.
type copier struct {
	manager *autocopy.Manager
	changed func()
	kick    chan struct{}
	work    sync.Mutex // Lo tiene quien esté usando los Vaults o sus copias.

	mu     sync.Mutex // Protege los campos siguientes.
	states map[autocopy.Key]*copyState
	paused int
	cancel context.CancelFunc
}

func newCopier(configDir string, changed func()) *copier {
	return &copier{
		manager: autocopy.New(configDir), changed: changed,
		kick: make(chan struct{}, 1), states: map[autocopy.Key]*copyState{},
	}
}

// StartAutoCopies pone al día las copias pendientes y sigue haciéndolo hasta que se
// cierra la aplicación. No es un método para no ofrecerlo a la interfaz.
func StartAutoCopies(s *Service) {
	s.running.Add(1)
	go func() {
		defer s.running.Done()
		s.copies.loop(s.base)
	}()
}

func (c *copier) loop(ctx context.Context) {
	c.scheduleAll(true)
	period := time.NewTicker(copyPeriod)
	defer period.Stop()
	for ctx.Err() == nil {
		key, wait := c.next()
		if wait <= 0 {
			c.run(ctx, key)
			continue
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
		case <-timer.C:
		case <-c.kick:
		case <-period.C:
			// Detecta cambios hechos con los comandos.
			c.scheduleAll(false)
		}
		timer.Stop()
	}
}

// next devuelve la copia que toca antes y cuánto falta.
func (c *copier) next() (autocopy.Key, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var first autocopy.Key
	wait := time.Hour
	for k, s := range c.states {
		if s.due.IsZero() {
			continue
		}
		if d := time.Until(s.due); d < wait {
			first, wait = k, d
		}
	}
	return first, wait
}

func (c *copier) run(ctx context.Context, k autocopy.Key) {
	c.work.Lock()
	defer c.work.Unlock()
	c.mu.Lock()
	s := c.states[k]
	if s == nil || c.paused > 0 {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c.cancel = cancel
	check, previous := s.check, *s
	s.due, s.state = time.Time{}, copyRunning
	c.mu.Unlock()
	c.changed()

	_, err := c.manager.Run(ctx, k, check)

	c.mu.Lock()
	c.cancel = nil
	switch {
	case err == nil:
		*s = copyState{state: copyDone, due: s.due}
	case ctx.Err() != nil:
		// La interrumpió el usuario; no es un fallo.
		*s = previous
		s.due = time.Now().Add(copyDelay)
	case errors.Is(err, domain.ErrCopyConflict):
		// No se reintenta: hace falta una decisión.
		*s = copyState{state: copyConflict, due: s.due}
	default:
		*s = copyState{state: copyFailed, code: application.ErrorCode(err), message: err.Error(), due: time.Now().Add(copyRetry), check: check}
	}
	c.mu.Unlock()
	c.changed()
}

// pause detiene la copia en curso y espera a que suelte el Vault. Hay que llamar a la
// función que devuelve para continuar.
func (c *copier) pause() (resume func()) {
	c.mu.Lock()
	c.paused++
	if c.cancel != nil {
		c.cancel()
	}
	c.mu.Unlock()
	c.work.Lock()
	return func() {
		c.mu.Lock()
		c.paused--
		c.mu.Unlock()
		c.work.Unlock()
		c.wake()
	}
}

func (c *copier) wake() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

// scheduleAll programa todas las copias configuradas y olvida las que ya no lo están.
func (c *copier) scheduleAll(check bool) {
	jobs, err := c.manager.Jobs()
	if err != nil {
		return // AutoCopies muestra el error.
	}
	c.mu.Lock()
	known := map[autocopy.Key]*copyState{}
	for _, j := range jobs {
		s := c.states[j.Key]
		if s == nil {
			s = &copyState{state: copyPending}
		}
		if s.due.IsZero() {
			s.due = time.Now()
			s.check = check
		}
		known[j.Key] = s
	}
	c.states = known
	c.mu.Unlock()
}

// schedule programa las copias que cumplan match.
func (c *copier) schedule(delay time.Duration, check bool, match func(autocopy.Key) bool) {
	c.mu.Lock()
	found := false
	for k, s := range c.states {
		if match(k) {
			found = true
			s.state, s.due, s.check = copyPending, time.Now().Add(delay), s.check || check
		}
	}
	c.mu.Unlock()
	if found {
		c.wake()
		c.changed()
	}
}

// vaultChanged programa las copias del Vault de path.
func (c *copier) vaultChanged(path string) {
	c.schedule(copyDelay, false, func(k autocopy.Key) bool { return k.Vault == path })
}

// AutoCopies devuelve las copias automáticas y su estado.
func (s *Service) AutoCopies() ([]AutoCopy, error) {
	jobs, err := s.copies.manager.Jobs()
	if err != nil {
		return nil, err
	}
	s.copies.mu.Lock()
	states := map[autocopy.Key]copyState{}
	for k, v := range maps.All(s.copies.states) {
		states[k] = *v
	}
	s.copies.mu.Unlock()
	list := []AutoCopy{}
	for _, j := range jobs {
		a := AutoCopy{Vault: j.Vault, Name: filepath.Base(j.Vault), Folder: j.Folder, State: copyPending}
		if !j.Time.IsZero() {
			a.Time = &j.Time
		}
		if st, ok := states[j.Key]; ok {
			a.State, a.Code, a.Message = st.state, st.code, st.message
		}
		list = append(list, a)
	}
	return list, nil
}

// SetAutoCopy activa o desactiva la copia automática de un Vault en folder, o en Google
// Drive si está vacío. Al desactivarla se conserva lo ya copiado.
func (s *Service) SetAutoCopy(path, folder string, enabled bool) error {
	k, err := autocopy.NewKey(path, folder)
	if err != nil {
		return err
	}
	if !enabled {
		defer s.copies.pause()()
		if err := s.copies.manager.Disable(k); err != nil {
			return err
		}
		s.copies.mu.Lock()
		delete(s.copies.states, k)
		s.copies.mu.Unlock()
		s.copies.changed()
		return nil
	}
	if err := s.copies.manager.Enable(k); err != nil {
		return err
	}
	s.copies.mu.Lock()
	if s.copies.states[k] == nil {
		s.copies.states[k] = &copyState{}
	}
	s.copies.mu.Unlock()
	s.copies.schedule(0, true, func(other autocopy.Key) bool { return other == k })
	return nil
}

// RetryAutoCopies vuelve a intentar ahora las copias con fallos o conflictos.
func (s *Service) RetryAutoCopies() {
	s.copies.mu.Lock()
	failed := []autocopy.Key{}
	for k, st := range s.copies.states {
		if st.state == copyFailed || st.state == copyConflict {
			failed = append(failed, k)
		}
	}
	s.copies.mu.Unlock()
	s.copies.schedule(0, true, func(k autocopy.Key) bool { return slices.Contains(failed, k) })
}
