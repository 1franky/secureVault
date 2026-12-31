package desktop

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/1franky/secureVault/internal/autocopy"
	"github.com/1franky/secureVault/internal/cloud"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

// openBrowser es variable solo para las pruebas.
var openBrowser = cloud.OpenBrowser

// CloudStatus describe la conexión con Google Drive.
type CloudStatus struct {
	Configured bool   `json:"configured"` // Ya se importó el archivo de credenciales.
	LoggedIn   bool   `json:"loggedIn"`
	Email      string `json:"email"`
}

// CloudStatus consulta la conexión guardada, sin usar la red.
func (s *Service) CloudStatus() (CloudStatus, error) {
	status, err := cloud.CurrentStatus()
	return CloudStatus(status), err
}

// CloudLogin inicia sesión en el navegador. clientPath es el archivo de credenciales
// de Google; vacío usa el de la vez anterior.
func (s *Service) CloudLogin(ctx context.Context, clientPath string) error {
	var data []byte
	if clientPath != "" {
		var err error
		if data, err = os.ReadFile(clientPath); err != nil {
			return err
		}
	}
	ctx, done := s.start(ctx, 0)
	defer done()
	_, err := cloud.Login(ctx, data, func(url string) { _ = openBrowser(url) })
	return err
}

// CloudLogout cierra la sesión en este equipo.
func (s *Service) CloudLogout() error { return cloud.Logout() }

// CloudPlace es una carpeta sincronizada que existe en este equipo.
type CloudPlace struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// CloudFolders describe dónde se pueden guardar copias sin usar Google Drive.
type CloudFolders struct {
	Selected string       `json:"selected"` // Vacío si aún no se eligió ninguna.
	Places   []CloudPlace `json:"places"`
}

// CloudFolders devuelve la carpeta de copias elegida y las de iCloud Drive y Proton
// Drive.
func (s *Service) CloudFolders() CloudFolders {
	f := CloudFolders{Places: []CloudPlace{}}
	if data, err := os.ReadFile(s.folderFile); err == nil {
		_ = json.Unmarshal(data, &f.Selected)
	}
	for _, p := range cloud.Places() {
		f.Places = append(f.Places, CloudPlace(p))
	}
	return f
}

// SetCloudFolder recuerda la carpeta de copias. No la crea ni mueve nada.
func (s *Service) SetCloudFolder(ctx context.Context, path string) error {
	data, err := json.Marshal(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.folderFile), 0o700); err != nil {
		return err
	}
	return files.Write(ctx, s.folderFile, true, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// CloudVault es una copia guardada en Google Drive o en una carpeta.
type CloudVault struct {
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	Complete bool      `json:"complete"`
	Files    int       `json:"files"`
	Bytes    int64     `json:"bytes"`
}

// CloudVaults devuelve las copias de folder, o las de Google Drive si está vacío.
func (s *Service) CloudVaults(ctx context.Context, folder string) ([]CloudVault, error) {
	c, err := cloud.Open(ctx, folder)
	if err != nil {
		return nil, err
	}
	found, err := c.List(ctx)
	if err != nil {
		return nil, err
	}
	list := []CloudVault{}
	for _, v := range found {
		list = append(list, CloudVault{v.Name, v.Created, v.Complete, v.Files, v.Bytes})
	}
	return list, nil
}

// CloudUpload guarda una copia del Vault de path, que no hace falta abrir. Con replace
// actualiza la existente; si había que conservarla aparte, devuelve su nuevo nombre.
func (s *Service) CloudUpload(ctx context.Context, folder, path string, replace bool) (string, error) {
	list, err := vault.Files(path)
	if err != nil {
		return "", err
	}
	var total int64
	for _, f := range list {
		total += f.Size
	}
	ctx, done := s.start(ctx, total)
	defer done()
	defer s.copies.pause()()
	c, err := cloud.Open(ctx, folder)
	if err != nil {
		return "", err
	}
	r, err := c.Upload(ctx, path, replace)
	if err != nil {
		return "", err
	}
	// Si también se copia automáticamente, esto resuelve un posible conflicto.
	s.copies.schedule(0, true, func(k autocopy.Key) bool { return k.Vault == path && k.Folder == folder })
	return r.Kept, nil
}

// CloudDownload recupera una copia en output, que no debe existir, y la añade a la
// lista de recientes.
func (s *Service) CloudDownload(ctx context.Context, folder, name, output string) error {
	connection, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := cloud.Open(connection, folder)
	if err != nil {
		return err
	}
	v, err := c.Find(ctx, name)
	if err != nil {
		return err
	}
	ctx, done := s.start(ctx, v.Bytes)
	defer done()
	defer s.copies.pause()()
	if err := c.Download(ctx, v, output); err != nil {
		return err
	}
	s.recent.add(output)
	return nil
}
