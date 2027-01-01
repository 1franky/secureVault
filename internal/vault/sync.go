package vault

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

// Este archivo contiene lo que necesita la sincronización entre equipos.

// ErrChanged indica que el Vault cambió mientras se preparaba una operación, que se
// puede repetir con el contenido nuevo.
var ErrChanged = errors.New("el Vault cambió durante la operación")

// ID identifica el Vault; sus copias lo comparten.
func (v *Vault) ID() string { return v.manifest.VaultID }

// Dir es la carpeta del Vault.
func (v *Vault) Dir() string { return v.dir }

// Key es la clave que cifra el contenido del Vault.
func (v *Vault) Key() *crypto.Identity { return v.key }

// UnlockKeys abre la clave protegida de dir/keys con la identidad o, si es nil, con
// la contraseña.
func UnlockKeys(dir string, identity *crypto.Identity, password string) (*crypto.Identity, error) {
	if identity != nil {
		return unwrapKey(dir, identityKeyName, func(wrapped []byte) (*crypto.Identity, error) {
			return crypto.UnwrapVaultKeyWithIdentity(wrapped, identity)
		})
	}
	return unwrapKey(dir, passwordKeyName, func(wrapped []byte) (*crypto.Identity, error) {
		return crypto.UnwrapVaultKeyWithPassword(wrapped, password)
	})
}

// CreateWithKeys crea en dir un Vault vacío que comparte la clave y el identificador
// de otro, con las claves protegidas de keysFrom/keys.
func CreateWithKeys(ctx context.Context, dir, keysFrom string, key *crypto.Identity, id string) (*Vault, error) {
	m := &manifest{Version: formatVersion, VaultID: id, Entries: []Entry{}}
	wrapped := map[string][]byte{}
	for _, name := range []string{identityKeyName, passwordKeyName} {
		data, err := readKey(keysFrom, name)
		if errors.Is(err, domain.ErrCredentialMismatch) {
			continue
		}
		if err != nil {
			return nil, err
		}
		wrapped[name] = data
	}
	if len(wrapped) == 0 {
		return nil, fmt.Errorf("faltan las claves protegidas: %w", domain.ErrCorrupted)
	}
	err := files.WriteDir(ctx, dir, func(tmp string) error {
		for _, name := range []string{"keys", objectsDir} {
			if err := os.Mkdir(filepath.Join(tmp, name), 0o700); err != nil {
				return fmt.Errorf("crear Vault: %w", err)
			}
		}
		for name, data := range wrapped {
			if err := writeKey(ctx, tmp, name, data, false); err != nil {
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

// Snapshot vuelve a leer el manifiesto y devuelve su contenido y la suma SHA-256 del
// archivo, que cambia con cada modificación.
func (v *Vault) Snapshot() ([]Entry, string, error) {
	unlock, err := Lock(filepath.Join(v.dir, lockName))
	if err != nil {
		return nil, "", err
	}
	defer unlock()
	m, sum, err := readManifestSum(v.dir, v.key)
	if err != nil {
		return nil, "", err
	}
	v.manifest = m
	return v.Entries(), sum, nil
}

// Replace cambia todo el contenido del Vault por entries, cuyos objetos ya deben
// estar. Si el manifiesto no es el de la suma expected, devuelve ErrChanged.
//
// Llama a before con la suma del manifiesto nuevo justo antes de publicarlo. Después
// elimina los objetos del contenido anterior que no estén en entries.
func (v *Vault) Replace(ctx context.Context, expected string, entries []Entry, before func(sum string) error) error {
	unlock, err := Lock(filepath.Join(v.dir, lockName))
	if err != nil {
		return err
	}
	defer unlock()
	current, sum, err := readManifestSum(v.dir, v.key)
	if err != nil {
		return err
	}
	if sum != expected {
		return ErrChanged
	}
	kept := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		kept[e.Object] = true
		if err := objectExists(objectPath(v.dir, e.Object)); err != nil {
			return fmt.Errorf("%s: %w", e.Path, err)
		}
	}
	next := *current
	next.Entries = entries
	data, err := encodeManifest(&next)
	if err != nil {
		return err
	}
	var sealed bytes.Buffer
	if err := crypto.EncryptToRecipient(&sealed, bytes.NewReader(data), v.key.Recipient()); err != nil {
		return err
	}
	if err := before(Sum(sealed.Bytes())); err != nil {
		return err
	}
	err = files.Write(ctx, filepath.Join(v.dir, manifestName), true, func(w io.Writer) error {
		_, err := w.Write(sealed.Bytes())
		return err
	})
	if err != nil {
		return err
	}
	v.manifest = &next
	var old []Entry
	for _, e := range current.Entries {
		if !kept[e.Object] {
			old = append(old, e)
		}
	}
	v.removeObjects(old)
	return nil
}

// Sum devuelve la suma SHA-256 de data.
func Sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// ObjectName es el nombre de archivo de un objeto.
func ObjectName(id string) string { return id + objectExt }

// ObjectPath es la ruta de un objeto del Vault.
func (v *Vault) ObjectPath(id string) string { return objectPath(v.dir, id) }

// HasObject indica si el objeto está en el Vault, aunque no figure en el manifiesto.
func (v *Vault) HasObject(id string) bool {
	info, err := os.Stat(objectPath(v.dir, id))
	return err == nil && info.Mode().IsRegular()
}

// ImportObject copia el objeto de e desde el archivo src, tras comprobar que su
// contenido es el que indica e. No cambia el manifiesto.
func (v *Vault) ImportObject(ctx context.Context, src string, e Entry) error {
	err := files.Process(ctx, src, objectPath(v.dir, e.Object), true, func(w io.Writer, r io.Reader) error {
		return v.decryptObject(io.Discard, io.TeeReader(r, w), e)
	})
	if err != nil {
		return fmt.Errorf("%s: %w", e.Path, err)
	}
	return nil
}

// PasswordKey devuelve password.age del Vault o de otra carpeta con keys, o nil si no
// usa contraseña.
func PasswordKey(dir string) ([]byte, error) {
	data, err := readKey(dir, passwordKeyName)
	if errors.Is(err, domain.ErrCredentialMismatch) {
		return nil, nil
	}
	return data, err
}

// SetPasswordKey sustituye password.age si su suma es todavía expected.
func (v *Vault) SetPasswordKey(ctx context.Context, expected string, data []byte) error {
	return v.update(func() error {
		current, err := readKey(v.dir, passwordKeyName)
		if err != nil {
			return err
		}
		if Sum(current) != expected {
			return ErrChanged
		}
		return writeKey(ctx, v.dir, passwordKeyName, data, true)
	})
}

// CopyKeys deja en dst/keys las claves protegidas del Vault. Solo escribe las que
// cambiaron.
func (v *Vault) CopyKeys(ctx context.Context, dst string) error {
	if err := os.MkdirAll(filepath.Join(dst, "keys"), 0o700); err != nil {
		return fmt.Errorf("copiar claves protegidas: %w", err)
	}
	for _, name := range []string{identityKeyName, passwordKeyName} {
		data, err := readKey(v.dir, name)
		if errors.Is(err, domain.ErrCredentialMismatch) {
			continue
		}
		if err != nil {
			return err
		}
		if old, err := readKey(dst, name); err == nil && bytes.Equal(old, data) {
			continue
		}
		if err := writeKey(ctx, dst, name, data, true); err != nil {
			return err
		}
	}
	return nil
}

// IsID indica si s tiene la forma de los identificadores de Vaults, objetos y equipos.
func IsID(s string) bool { return isHex(s, 16) }

// IsSum indica si s tiene la forma de una suma SHA-256.
func IsSum(s string) bool { return isHex(s, 32) }

// NewID crea un identificador aleatorio.
func NewID() string { return newID() }

// Valid comprueba los datos de una entrada, sin contar con las demás.
func (e Entry) Valid() bool {
	if !fs.ValidPath(e.Path) || e.Path == "." {
		return false
	}
	if e.IsDir() {
		return e.Object == "" && e.SHA256 == "" && e.Size == 0
	}
	return e.Type == typeFile && IsID(e.Object) && IsSum(e.SHA256) && e.Size >= 0
}
