// Package vault organiza archivos cifrados en un directorio con un manifiesto
// también cifrado. El formato se describe en docs/formato-vault.md.
package vault

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

const (
	manifestName    = "manifest.sv"
	objectsDir      = "objects"
	objectExt       = ".sv"
	lockName        = "lock"
	maxWrappedKey   = 64 << 10
	identityKeyName = "identity.age"
	passwordKeyName = "password.age"
)

func keyPath(dir, name string) string { return filepath.Join(dir, "keys", name) }

func objectPath(dir, id string) string { return filepath.Join(dir, objectsDir, id+objectExt) }

// Vault es un Vault abierto. No admite uso simultáneo desde varias goroutines.
type Vault struct {
	dir      string
	key      *crypto.Identity
	manifest *manifest
}

// Create crea un Vault vacío en dir, que no debe existir. Las credenciales deben
// ser exactamente las que exige mode.
func Create(ctx context.Context, dir string, mode domain.Mode, recipient *crypto.Recipient, password string) (*Vault, error) {
	key, err := crypto.GenerateIdentity()
	if err != nil {
		return nil, err
	}
	wrapped, err := crypto.WrapVaultKey(key, mode, recipient, password)
	if err != nil {
		return nil, err
	}
	m := &manifest{Version: formatVersion, VaultID: newID(), Entries: []Entry{}}
	err = files.WriteDir(ctx, dir, func(tmp string) error {
		for _, name := range []string{"keys", objectsDir} {
			if err := os.Mkdir(filepath.Join(tmp, name), 0o700); err != nil {
				return fmt.Errorf("crear Vault: %w", err)
			}
		}
		if wrapped.Identity != nil {
			if err := writeKey(ctx, tmp, identityKeyName, wrapped.Identity, false); err != nil {
				return err
			}
		}
		if wrapped.Password != nil {
			if err := writeKey(ctx, tmp, passwordKeyName, wrapped.Password, false); err != nil {
				return err
			}
		}
		return writeManifest(ctx, tmp, key, m, false)
	})
	if err != nil {
		return nil, err
	}
	return &Vault{dir, key, m}, nil
}

// OpenWithIdentity abre un Vault con la identidad del usuario.
func OpenWithIdentity(dir string, identity *crypto.Identity) (*Vault, error) {
	return open(dir, identityKeyName, func(wrapped []byte) (*crypto.Identity, error) {
		return crypto.UnwrapVaultKeyWithIdentity(wrapped, identity)
	})
}

// OpenWithPassword abre un Vault con su contraseña.
func OpenWithPassword(dir, password string) (*Vault, error) {
	return open(dir, passwordKeyName, func(wrapped []byte) (*crypto.Identity, error) {
		return crypto.UnwrapVaultKeyWithPassword(wrapped, password)
	})
}

func open(dir, keyName string, unwrap func([]byte) (*crypto.Identity, error)) (*Vault, error) {
	if _, err := os.Stat(filepath.Join(dir, manifestName)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", dir, domain.ErrNotVault)
		}
		return nil, fmt.Errorf("abrir Vault: %w", err)
	}
	key, err := unwrapKey(dir, keyName, unwrap)
	if err != nil {
		return nil, err
	}
	m, err := readManifest(dir, key)
	if err != nil {
		return nil, err
	}
	return &Vault{dir, key, m}, nil
}

func unwrapKey(dir, name string, unwrap func([]byte) (*crypto.Identity, error)) (*crypto.Identity, error) {
	wrapped, err := readKey(dir, name)
	if err != nil {
		return nil, err
	}
	return unwrap(wrapped)
}

func readKey(dir, name string) ([]byte, error) {
	f, err := files.Open(keyPath(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("este Vault no tiene %s: %w", name, domain.ErrCredentialMismatch)
	}
	if err != nil {
		return nil, fmt.Errorf("leer clave protegida: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxWrappedKey+1))
	if err != nil {
		return nil, fmt.Errorf("leer clave protegida: %w", err)
	}
	if len(data) > maxWrappedKey {
		return nil, fmt.Errorf("%s: %w", name, domain.ErrCorrupted)
	}
	return data, nil
}

func writeKey(ctx context.Context, dir, name string, data []byte, overwrite bool) error {
	return files.Write(ctx, keyPath(dir, name), overwrite, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// Entries devuelve el contenido del Vault; cada directorio precede a lo que
// contiene.
func (v *Vault) Entries() []Entry { return slices.Clone(v.manifest.Entries) }

// Size devuelve el tamaño total de los archivos sin cifrar.
func (v *Vault) Size() int64 {
	var total int64
	for _, e := range v.manifest.Entries {
		total += e.Size
	}
	return total
}

// IsVault indica si dir parece un Vault.
func IsVault(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, manifestName))
	return err == nil && info.Mode().IsRegular()
}

// Mode indica con qué credenciales se puede abrir el Vault de dir.
func Mode(dir string) (domain.Mode, error) {
	if !IsVault(dir) {
		return "", fmt.Errorf("%s: %w", dir, domain.ErrNotVault)
	}
	return KeysMode(dir)
}

// KeysMode indica qué credenciales abren las claves protegidas que hay en dir/keys.
func KeysMode(dir string) (domain.Mode, error) {
	exists := func(name string) bool {
		_, err := os.Stat(keyPath(dir, name))
		return err == nil
	}
	switch identity, password := exists(identityKeyName), exists(passwordKeyName); {
	case identity && password:
		return domain.ModeBoth, nil
	case identity:
		return domain.ModeIdentity, nil
	case password:
		return domain.ModePassword, nil
	default:
		return "", fmt.Errorf("%s: faltan las claves protegidas: %w", dir, domain.ErrCorrupted)
	}
}

// split separa las entradas en las ajenas a name y las que son name o están
// dentro de él.
func (v *Vault) split(name string) (others, matching []Entry) {
	for _, e := range v.manifest.Entries {
		if e.Path == name || strings.HasPrefix(e.Path, name+"/") {
			matching = append(matching, e)
		} else {
			others = append(others, e)
		}
	}
	return others, matching
}

// removeObjects elimina los objetos de entries, que ya no deben figurar en el
// manifiesto. Si alguno no se puede borrar, queda sin referencia; véase Clean.
func (v *Vault) removeObjects(entries []Entry) {
	for _, e := range entries {
		if !e.IsDir() {
			_ = os.Remove(objectPath(v.dir, e.Object))
		}
	}
}

// Remove quita del Vault un archivo, o una carpeta con todo su contenido, y
// devuelve cuántos archivos quitó.
func (v *Vault) Remove(ctx context.Context, entryPath string) (int, error) {
	count := 0
	err := v.update(func() error {
		kept, removed := v.split(entryPath)
		if len(removed) == 0 {
			return fmt.Errorf("%q: %w", entryPath, domain.ErrEntryNotFound)
		}
		next := *v.manifest
		next.Entries = append([]Entry{}, kept...)
		if err := writeManifest(ctx, v.dir, v.key, &next, true); err != nil {
			return err
		}
		v.manifest = &next
		v.removeObjects(removed)
		for _, e := range removed {
			if !e.IsDir() {
				count++
			}
		}
		return nil
	})
	return count, err
}

// ChangePassword reemplaza la contraseña sin volver a cifrar los objetos. El
// Vault debe usar ya una contraseña.
//
// No revoca el acceso de quien conserve una copia anterior del Vault y la
// contraseña antigua.
func (v *Vault) ChangePassword(ctx context.Context, password string) error {
	return v.update(func() error {
		if _, err := os.Stat(keyPath(v.dir, passwordKeyName)); errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("este Vault no usa contraseña: %w", domain.ErrCredentialMismatch)
		} else if err != nil {
			return fmt.Errorf("cambiar contraseña: %w", err)
		}
		wrapped, err := crypto.WrapVaultKey(v.key, domain.ModePassword, nil, password)
		if err != nil {
			return err
		}
		return writeKey(ctx, v.dir, passwordKeyName, wrapped.Password, true)
	})
}

// update ejecuta fn con el Vault bloqueado y el manifiesto al día, para no
// perder los cambios de otro proceso.
func (v *Vault) update(fn func() error) error {
	unlock, err := Lock(filepath.Join(v.dir, lockName))
	if err != nil {
		return err
	}
	defer unlock()
	m, err := readManifest(v.dir, v.key)
	if err != nil {
		return err
	}
	v.manifest = m
	return fn()
}

// unreferenced devuelve los objetos que no figuran en el manifiesto y los
// temporales de operaciones interrumpidas. Ignora los archivos ajenos.
func (v *Vault) unreferenced() ([]string, error) {
	used := map[string]bool{}
	for _, e := range v.manifest.Entries {
		if !e.IsDir() {
			used[e.Object] = true
		}
	}
	list, err := os.ReadDir(filepath.Join(v.dir, objectsDir))
	if err != nil {
		return nil, fmt.Errorf("listar objetos: %w", err)
	}
	var names []string
	for _, f := range list {
		if !f.Type().IsRegular() {
			continue
		}
		id, isObject := strings.CutSuffix(f.Name(), objectExt)
		isTemp, _ := filepath.Match(files.TempPattern, f.Name())
		if isTemp || (isObject && isHex(id, 16) && !used[id]) {
			names = append(names, f.Name())
		}
	}
	return names, nil
}

// Clean elimina los objetos sin referencia y devuelve cuántos eran.
//
// No debe ejecutarse de forma automática: si un servicio de nube repuso un
// manifiesto anterior, esos objetos pueden ser los archivos más recientes.
func (v *Vault) Clean() (int, error) {
	count := 0
	err := v.update(func() error {
		names, err := v.unreferenced()
		if err != nil {
			return err
		}
		for _, name := range names {
			if err := os.Remove(filepath.Join(v.dir, objectsDir, name)); err != nil {
				return fmt.Errorf("eliminar objeto: %w", err)
			}
			count++
		}
		return nil
	})
	return count, err
}
