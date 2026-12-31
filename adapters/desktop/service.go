// Package desktop expone los casos de uso a la aplicación de escritorio. No
// depende de Wails: los métodos exportados de Service son los que puede llamar la
// interfaz.
package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/1franky/secureVault/internal/application"
	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/keys"
	"github.com/1franky/secureVault/internal/vault"
)

// Eventos que recibe la interfaz.
const (
	EventProgress = "progress"
	EventLocked   = "vault-locked"
)

// lockAfter es el tiempo sin uso tras el que se cierra el Vault abierto.
const lockAfter = 10 * time.Minute

// Progress informa del avance de la operación en curso. Total es 0 si no se conoce.
type Progress struct {
	Done  int64 `json:"done"`
	Total int64 `json:"total"`
}

// Service mantiene como máximo un Vault abierto.
type Service struct {
	version string
	recent  *recentList
	// folderFile guarda la carpeta de copias elegida.
	folderFile string
	copies     *copier
	emit       func(event string, data any)

	base     context.Context
	shutdown context.CancelFunc
	running  sync.WaitGroup

	mu       sync.Mutex // Protege los campos siguientes y serializa el uso del Vault.
	open     *vault.Vault
	openPath string
	lastUsed time.Time
	timer    *time.Timer
}

// NewService crea el servicio. configDir guarda la lista de Vaults recientes y emit
// envía eventos a la interfaz.
func NewService(version, configDir string, emit func(event string, data any)) *Service {
	base, shutdown := context.WithCancel(context.Background())
	return &Service{
		version: version, recent: &recentList{path: filepath.Join(configDir, "recent.json")}, emit: emit,
		folderFile: filepath.Join(configDir, "copies.json"),
		copies:     newCopier(configDir, func() { emit(EventAutoCopy, nil) }),
		base:       base, shutdown: shutdown,
	}
}

// ServiceShutdown cancela las operaciones en curso al cerrar la aplicación y espera
// a que eliminen sus temporales, que pueden contener datos sin cifrar.
func (s *Service) ServiceShutdown() error {
	s.shutdown()
	done := make(chan struct{})
	go func() { s.running.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	return nil
}

// start prepara una operación larga: se cancela desde la interfaz o al cerrar la
// aplicación, e informa de su avance.
func (s *Service) start(ctx context.Context, total int64) (context.Context, func()) {
	s.running.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.base, cancel)
	var done int64
	var last time.Time
	ctx = files.WithProgress(ctx, func(n int) {
		done += int64(n)
		if time.Since(last) >= 100*time.Millisecond {
			last = time.Now()
			s.emit(EventProgress, Progress{done, total})
		}
	})
	return ctx, func() {
		stop()
		cancel()
		s.running.Done()
	}
}

// MarshalError convierte un error en el objeto que recibe la interfaz.
func MarshalError(err error) []byte {
	b, _ := json.Marshal(map[string]string{"code": application.ErrorCode(err), "message": err.Error()})
	return b
}

// Identity es una identidad guardada. No incluye la clave privada.
type Identity struct {
	Name      string `json:"name"`
	Recipient string `json:"recipient"`
}

// Status es el estado general que muestra la pantalla de inicio.
type Status struct {
	Version      string     `json:"version"`
	KeyringError string     `json:"keyringError"` // Vacío si el almacén funciona.
	Identities   []Identity `json:"identities"`
}

// Status devuelve la versión y las identidades disponibles.
func (s *Service) Status() Status {
	status := Status{Version: s.version, Identities: []Identity{}}
	names, err := keys.List()
	for _, name := range names {
		var id *crypto.Identity
		if id, err = keys.Get(name); err != nil {
			break
		}
		status.Identities = append(status.Identities, Identity{name, id.Recipient().String()})
	}
	if err != nil {
		status.KeyringError = err.Error()
	}
	return status
}

// GenerateIdentity crea una identidad y la guarda en el almacén del sistema.
func (s *Service) GenerateIdentity(name string) error {
	id, err := crypto.GenerateIdentity()
	if err != nil {
		return err
	}
	return keys.Save(name, id)
}

// BackupIdentity guarda en path un respaldo protegido con contraseña.
func (s *Service) BackupIdentity(ctx context.Context, name, path, password string) error {
	if err := domain.CheckNewPassword(password); err != nil {
		return err
	}
	id, err := keys.Get(name)
	if err != nil {
		return err
	}
	return keys.WriteBackup(ctx, path, id, password)
}

// ImportIdentity recupera una identidad desde un respaldo.
func (s *Service) ImportIdentity(path, name, password string) error {
	id, err := keys.ReadBackup(path, password)
	if err != nil {
		return err
	}
	return keys.Save(name, id)
}

// PathInfo describe un elemento elegido por el usuario.
type PathInfo struct {
	Path string `json:"path"`
	Name string `json:"name"`
	// Kind es "file", "folder", "encrypted" o "vault".
	Kind string `json:"kind"`
	// Mode indica cómo se abren los elementos cifrados.
	Mode domain.Mode `json:"mode"`
	Size int64       `json:"size"`
}

// Inspect identifica un archivo o carpeta sin abrir su contenido.
func (s *Service) Inspect(path string) (PathInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return PathInfo{}, err
	}
	p := PathInfo{Path: path, Name: filepath.Base(path), Kind: "file"}
	switch {
	case vault.IsVault(path):
		p.Kind = "vault"
		p.Mode, err = vault.Mode(path)
	case info.IsDir():
		p.Kind = "folder"
	default:
		p.Size = info.Size()
		if filepath.Ext(path) == application.FileExt {
			p.Kind = "encrypted"
			p.Mode, err = application.FileMode(path)
		}
	}
	return p, err
}

// EncryptOutput propone el destino al cifrar source.
func (s *Service) EncryptOutput(source string, mode domain.Mode) (string, error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", err
	}
	return application.EncryptOutput(source, application.NeedsVault(info, mode))
}

// DecryptOutput propone el destino al descifrar source, o "" si no se puede deducir.
func (s *Service) DecryptOutput(source string) string {
	output, ok := application.DecryptOutput(source, vault.IsVault(source))
	if !ok {
		return ""
	}
	return output
}

// Credential abre datos existentes: con Password si no está vacía o, si no, con la
// identidad guardada.
type Credential struct {
	Identity string `json:"identity"`
	Password string `json:"password"`
}

func (c Credential) identity() (*crypto.Identity, error) {
	if c.Password != "" {
		return nil, nil
	}
	if c.Identity == "" {
		return nil, domain.ErrEmptyPassword
	}
	return keys.Get(c.Identity)
}

// protect obtiene las credenciales para datos nuevos según el modo.
func protect(mode domain.Mode, identity, password string) (*crypto.Recipient, string, error) {
	if _, err := domain.ParseMode(string(mode)); err != nil {
		return nil, "", err
	}
	var recipient *crypto.Recipient
	if mode != domain.ModePassword {
		id, err := keys.Get(identity)
		if err != nil {
			return nil, "", err
		}
		recipient = id.Recipient()
	}
	if mode == domain.ModeIdentity {
		return recipient, "", nil
	}
	return recipient, password, domain.CheckNewPassword(password)
}

// EncryptRequest describe qué cifrar y cómo.
type EncryptRequest struct {
	Source   string      `json:"source"`
	Output   string      `json:"output"`
	Mode     domain.Mode `json:"mode"`
	Identity string      `json:"identity"`
	Password string      `json:"password"`
}

// EncryptResult resume un cifrado o una adición a un Vault.
type EncryptResult struct {
	Output  string   `json:"output"`
	IsVault bool     `json:"isVault"`
	Files   int      `json:"files"`
	Bytes   int64    `json:"bytes"`
	Skipped []string `json:"skipped"` // Enlaces y archivos especiales, que no se guardan.
}

// Encrypt cifra un archivo o una carpeta. Nunca sobrescribe el destino.
func (s *Service) Encrypt(ctx context.Context, req EncryptRequest) (EncryptResult, error) {
	info, err := os.Stat(req.Source)
	if err != nil {
		return EncryptResult{}, err
	}
	recipient, password, err := protect(req.Mode, req.Identity, req.Password)
	if err != nil {
		return EncryptResult{}, err
	}
	result := EncryptResult{Output: req.Output, IsVault: application.NeedsVault(info, req.Mode), Files: 1, Bytes: info.Size(), Skipped: []string{}}
	total := info.Size()
	if info.IsDir() {
		total = 0
	}
	ctx, done := s.start(ctx, total)
	defer done()
	if !result.IsVault {
		return result, application.EncryptFile(ctx, application.EncryptFileRequest{
			Source: req.Source, Destination: req.Output, Recipient: recipient, Password: password,
		})
	}
	report, err := application.EncryptToVault(ctx, application.EncryptToVaultRequest{
		Source: req.Source, Destination: req.Output, Mode: req.Mode, Recipient: recipient, Password: password,
	})
	if err != nil {
		return EncryptResult{}, err
	}
	s.recent.add(req.Output)
	result.Files, result.Bytes, result.Skipped = report.Files, report.Bytes, append(result.Skipped, report.Skipped...)
	return result, nil
}

// DecryptFile descifra un archivo .sv. Nunca sobrescribe el destino.
func (s *Service) DecryptFile(ctx context.Context, source, output string, c Credential) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	id, err := c.identity()
	if err != nil {
		return err
	}
	ctx, done := s.start(ctx, info.Size())
	defer done()
	return application.DecryptFile(ctx, application.DecryptFileRequest{Source: source, Destination: output, Identity: id, Password: c.Password})
}

// VerifyFile comprueba que un archivo .sv se puede recuperar completo.
func (s *Service) VerifyFile(ctx context.Context, source string, c Credential) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	id, err := c.identity()
	if err != nil {
		return err
	}
	ctx, done := s.start(ctx, info.Size())
	defer done()
	return application.VerifyFile(ctx, source, id, c.Password)
}

func errNoOpenVault() error {
	return fmt.Errorf("el Vault está cerrado: %w", domain.ErrCredentialMismatch)
}
