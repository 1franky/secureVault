package crypto

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/1franky/secureVault/internal/domain"
)

// WrappedKey contiene la clave de un Vault protegida según su modo. Cada campo
// es un archivo age independiente, o nil si el modo no lo usa.
type WrappedKey struct {
	Identity []byte // keys/identity.age
	Password []byte // keys/password.age
}

// WrapVaultKey protege la clave de un Vault con las credenciales que exige mode.
// Las credenciales que el modo no usa se rechazan, para no dar a entender que
// también permiten abrir el Vault.
func WrapVaultKey(key *Identity, mode domain.Mode, recipient *Recipient, password string) (WrappedKey, error) {
	if _, err := domain.ParseMode(string(mode)); err != nil {
		return WrappedKey{}, err
	}
	useIdentity := mode == domain.ModeIdentity || mode == domain.ModeBoth
	usePassword := mode == domain.ModePassword || mode == domain.ModeBoth
	if useIdentity != (recipient != nil) || usePassword != (password != "") {
		return WrappedKey{}, fmt.Errorf("modo %s: %w", mode, domain.ErrCredentialMismatch)
	}

	var wrapped WrappedKey
	if useIdentity {
		var buf bytes.Buffer
		if err := EncryptToRecipient(&buf, strings.NewReader(key.Secret()), recipient); err != nil {
			return WrappedKey{}, fmt.Errorf("proteger clave con identidad: %w", err)
		}
		wrapped.Identity = buf.Bytes()
	}
	if usePassword {
		var buf bytes.Buffer
		if err := EncryptWithPassword(&buf, strings.NewReader(key.Secret()), password); err != nil {
			return WrappedKey{}, fmt.Errorf("proteger clave con contraseña: %w", err)
		}
		wrapped.Password = buf.Bytes()
	}
	return wrapped, nil
}

// UnwrapVaultKeyWithIdentity recupera la clave de un Vault desde identity.age.
func UnwrapVaultKeyWithIdentity(wrapped []byte, identity *Identity) (*Identity, error) {
	return unwrapVaultKey(func(dst io.Writer) error {
		return DecryptWithIdentity(dst, bytes.NewReader(wrapped), identity)
	})
}

// UnwrapVaultKeyWithPassword recupera la clave de un Vault desde password.age.
func UnwrapVaultKeyWithPassword(wrapped []byte, password string) (*Identity, error) {
	return unwrapVaultKey(func(dst io.Writer) error {
		return DecryptWithPassword(dst, bytes.NewReader(wrapped), password)
	})
}

func unwrapVaultKey(decrypt func(io.Writer) error) (*Identity, error) {
	var buf bytes.Buffer
	if err := decrypt(&buf); err != nil {
		return nil, fmt.Errorf("abrir clave de Vault: %w", err)
	}
	key, err := ParseIdentity(buf.String())
	if err != nil {
		return nil, fmt.Errorf("clave de Vault: %w", domain.ErrCorrupted)
	}
	return key, nil
}
