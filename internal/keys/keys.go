// Package keys guarda las identidades del usuario en el almacén seguro del
// sistema operativo y gestiona sus respaldos.
package keys

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/zalando/go-keyring"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

const (
	service       = "securevault"
	maxBackupSize = 64 << 10
)

var validName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Get devuelve la identidad guardada con ese nombre.
func Get(name string) (*crypto.Identity, error) {
	secret, err := keyring.Get(service, name)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, fmt.Errorf("%q: %w", name, domain.ErrKeyNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("leer el almacén de claves del sistema: %w", err)
	}
	return crypto.ParseIdentity(secret)
}

// Save guarda una identidad. Nunca reemplaza otra existente, porque sus datos
// quedarían inaccesibles.
func Save(name string, identity *crypto.Identity) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("%q: el nombre solo admite letras sin acento, números, - y _ (máximo 64)", name)
	}
	_, err := keyring.Get(service, name)
	if err == nil {
		return fmt.Errorf("%q: %w", name, domain.ErrKeyExists)
	}
	if !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("leer el almacén de claves del sistema: %w", err)
	}
	if err := keyring.Set(service, name, identity.Secret()); err != nil {
		return fmt.Errorf("guardar en el almacén de claves del sistema: %w", err)
	}
	// Se relee porque una identidad que no se guardó bien implica perder datos.
	saved, err := Get(name)
	if err != nil {
		return fmt.Errorf("comprobar la identidad guardada: %w", err)
	}
	if saved.Secret() != identity.Secret() {
		return errors.New("el almacén de claves del sistema no guardó bien la identidad")
	}
	return nil
}

// List devuelve los nombres de las identidades guardadas. Un error indica que el
// almacén del sistema no está disponible.
func List() ([]string, error) {
	names, err := keyring.ListUsers(service)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return nil, fmt.Errorf("leer el almacén de claves del sistema: %w", err)
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// WriteBackup guarda la identidad en un archivo cifrado con contraseña.
func WriteBackup(ctx context.Context, path string, identity *crypto.Identity, password string) error {
	return files.Write(ctx, path, false, func(w io.Writer) error {
		return crypto.EncryptWithPassword(w, strings.NewReader(identity.Secret()+"\n"), password)
	})
}

// ReadBackup lee una identidad desde un archivo creado con WriteBackup.
func ReadBackup(path, password string) (*crypto.Identity, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("abrir respaldo: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxBackupSize {
		return nil, fmt.Errorf("%s no es un respaldo de identidad: %w", path, domain.ErrCorrupted)
	}
	f, err := files.Open(path)
	if err != nil {
		return nil, fmt.Errorf("abrir respaldo: %w", err)
	}
	defer func() { _ = f.Close() }()
	var secret strings.Builder
	if err := crypto.DecryptWithPassword(&secret, f, password); err != nil {
		return nil, fmt.Errorf("abrir respaldo: %w", err)
	}
	return crypto.ParseIdentity(strings.TrimSpace(secret.String()))
}
