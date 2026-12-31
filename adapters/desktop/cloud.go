package desktop

import (
	"context"
	"os"
	"time"

	"github.com/1franky/secureVault/internal/cloud"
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

// CloudVault es una copia guardada en la nube.
type CloudVault struct {
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	Complete bool      `json:"complete"`
	Files    int       `json:"files"`
	Bytes    int64     `json:"bytes"`
}

// CloudVaults devuelve las copias guardadas en la nube.
func (s *Service) CloudVaults(ctx context.Context) ([]CloudVault, error) {
	c, err := cloud.Connect(ctx)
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

// CloudUpload sube una copia del Vault de path, que no hace falta abrir. Con replace
// sustituye la copia existente.
func (s *Service) CloudUpload(ctx context.Context, path string, replace bool) error {
	list, err := vault.Files(path)
	if err != nil {
		return err
	}
	var total int64
	for _, f := range list {
		total += f.Size
	}
	ctx, done := s.start(ctx, total)
	defer done()
	c, err := cloud.Connect(ctx)
	if err != nil {
		return err
	}
	_, err = c.Upload(ctx, path, replace)
	return err
}

// CloudDownload recupera una copia en output, que no debe existir, y la añade a la
// lista de recientes.
func (s *Service) CloudDownload(ctx context.Context, name, output string) error {
	connection, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := cloud.Connect(connection)
	if err != nil {
		return err
	}
	v, err := c.Find(ctx, name)
	if err != nil {
		return err
	}
	ctx, done := s.start(ctx, v.Bytes)
	defer done()
	if err := c.Download(ctx, v, output); err != nil {
		return err
	}
	s.recent.add(output)
	return nil
}
