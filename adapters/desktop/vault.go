package desktop

import (
	"context"
	"path/filepath"
	"time"

	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/vault"
)

// VaultInfo es un Vault de la lista de recientes.
type VaultInfo struct {
	Path string `json:"path"`
	Name string `json:"name"`
	// Mode está vacío si el Vault ya no está en esa ruta.
	Mode domain.Mode `json:"mode"`
}

// VaultEntry es un archivo o carpeta de un Vault.
type VaultEntry struct {
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
}

// VaultContents es el contenido del Vault abierto.
type VaultContents struct {
	VaultInfo
	Entries []VaultEntry `json:"entries"`
	Files   int          `json:"files"`
	Bytes   int64        `json:"bytes"`
}

// VerifyResult es el resultado de verificar un Vault.
type VerifyResult struct {
	Files        int      `json:"files"`
	Damaged      []string `json:"damaged"`
	Unreferenced int      `json:"unreferenced"`
}

func describe(path string) VaultInfo {
	mode, _ := vault.Mode(path)
	return VaultInfo{Path: path, Name: filepath.Base(path), Mode: mode}
}

// Vaults devuelve los Vaults usados recientemente.
func (s *Service) Vaults() []VaultInfo {
	list := []VaultInfo{}
	for _, path := range s.recent.load() {
		list = append(list, describe(path))
	}
	return list
}

// ForgetVault quita un Vault de la lista sin tocar sus archivos.
func (s *Service) ForgetVault(path string) { s.recent.remove(path) }

// CreateVault crea un Vault vacío y lo deja abierto.
func (s *Service) CreateVault(ctx context.Context, path string, mode domain.Mode, identity, password string) (VaultContents, error) {
	recipient, password, err := protect(mode, identity, password)
	if err != nil {
		return VaultContents{}, err
	}
	v, err := vault.Create(ctx, path, mode, recipient, password)
	if err != nil {
		return VaultContents{}, err
	}
	return s.keepOpen(v, path), nil
}

// OpenVault abre un Vault y cierra el anterior.
func (s *Service) OpenVault(path string, c Credential) (VaultContents, error) {
	id, err := c.identity()
	if err != nil {
		return VaultContents{}, err
	}
	var v *vault.Vault
	if id != nil {
		v, err = vault.OpenWithIdentity(path, id)
	} else {
		v, err = vault.OpenWithPassword(path, c.Password)
	}
	if err != nil {
		return VaultContents{}, err
	}
	return s.keepOpen(v, path), nil
}

func (s *Service) keepOpen(v *vault.Vault, path string) VaultContents {
	s.recent.add(path)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open, s.openPath, s.lastUsed = v, path, time.Now()
	if s.timer == nil {
		s.timer = time.AfterFunc(lockAfter, s.lockIfIdle)
	} else {
		s.timer.Reset(lockAfter)
	}
	return s.contents()
}

// lockIfIdle cierra el Vault si nadie lo ha usado. Si hay una operación en curso,
// espera a que termine y vuelve a contar desde ese momento.
func (s *Service) lockIfIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		return
	}
	if idle := time.Since(s.lastUsed); idle < lockAfter {
		s.timer.Reset(lockAfter - idle)
		return
	}
	s.open, s.openPath = nil, ""
	s.emit(EventLocked, nil)
}

// CloseVault cierra el Vault abierto y descarta su clave.
func (s *Service) CloseVault() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open, s.openPath = nil, ""
}

// use ejecuta fn con el Vault abierto como operación larga y cancelable.
func (s *Service) use(ctx context.Context, sized bool, fn func(context.Context, *vault.Vault) error) (VaultContents, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		return VaultContents{}, errNoOpenVault()
	}
	var total int64
	if sized {
		total = s.open.Size()
	}
	ctx, done := s.start(ctx, total)
	defer done()
	defer func() { s.lastUsed = time.Now() }()
	if err := fn(ctx, s.open); err != nil {
		return VaultContents{}, err
	}
	return s.contents(), nil
}

// modify es como use, para operaciones que cambian el Vault: detiene antes su copia
// automática, que lo bloquea, y la programa después.
func (s *Service) modify(ctx context.Context, fn func(context.Context, *vault.Vault) error) (VaultContents, error) {
	defer s.copies.pause()()
	contents, err := s.use(ctx, false, fn)
	if err == nil {
		s.copies.vaultChanged(contents.Path)
	}
	return contents, err
}

func (s *Service) contents() VaultContents {
	c := VaultContents{VaultInfo: describe(s.openPath), Entries: []VaultEntry{}, Bytes: s.open.Size()}
	for _, e := range s.open.Entries() {
		c.Entries = append(c.Entries, VaultEntry{e.Path, e.IsDir(), e.Size})
		if !e.IsDir() {
			c.Files++
		}
	}
	return c
}

// AddResult es el resultado de añadir un elemento.
type AddResult struct {
	Contents VaultContents `json:"contents"`
	Skipped  []string      `json:"skipped"`
}

// AddToVault añade un archivo o carpeta al Vault abierto. Con replace sustituye el
// elemento que tenga el mismo nombre.
func (s *Service) AddToVault(ctx context.Context, source string, replace bool) (AddResult, error) {
	skipped := []string{}
	contents, err := s.modify(ctx, func(ctx context.Context, v *vault.Vault) error {
		report, err := v.Add(ctx, source, replace)
		skipped = append(skipped, report.Skipped...)
		return err
	})
	return AddResult{contents, skipped}, err
}

// RemoveFromVault quita un elemento del Vault abierto de forma definitiva.
func (s *Service) RemoveFromVault(ctx context.Context, entry string) (VaultContents, error) {
	return s.modify(ctx, func(ctx context.Context, v *vault.Vault) error {
		_, err := v.Remove(ctx, entry)
		return err
	})
}

// RestoreVault descifra el Vault abierto en output, que no debe existir.
func (s *Service) RestoreVault(ctx context.Context, output string) error {
	_, err := s.use(ctx, true, func(ctx context.Context, v *vault.Vault) error { return v.Restore(ctx, output) })
	return err
}

// VerifyVault comprueba que todo el contenido del Vault abierto se puede recuperar.
func (s *Service) VerifyVault(ctx context.Context) (VerifyResult, error) {
	result := VerifyResult{Damaged: []string{}}
	_, err := s.use(ctx, true, func(ctx context.Context, v *vault.Vault) error {
		report, err := v.Verify(ctx)
		result.Files, result.Unreferenced = report.Files, report.Unreferenced
		result.Damaged = append(result.Damaged, report.Damaged...)
		return err
	})
	return result, err
}

// ChangeVaultPassword cambia la contraseña del Vault abierto.
func (s *Service) ChangeVaultPassword(ctx context.Context, password string) error {
	if err := domain.CheckNewPassword(password); err != nil {
		return err
	}
	_, err := s.modify(ctx, func(ctx context.Context, v *vault.Vault) error { return v.ChangePassword(ctx, password) })
	return err
}
