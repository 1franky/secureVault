package crypto

import (
	"bytes"
	"fmt"
	"io"
	"testing"

	"filippo.io/age"

	"github.com/1franky/secureVault/internal/domain"
)

const (
	// defaultWorkFactor es log2(N) de Scrypt: unos 256 MiB de memoria por uso.
	defaultWorkFactor = 18
	// maxWorkFactor limita la memoria que puede exigir un archivo ajeno a cerca
	// de 1 GiB. El límite predeterminado de age permite unos 4 GiB.
	maxWorkFactor = 20
)

// workFactor es variable solo para que las pruebas no paguen el costo completo.
var workFactor = defaultWorkFactor

// UseFastPasswordsInTests reduce el costo de las contraseñas en las pruebas de
// otros paquetes. Fuera de go test provoca un panic, para que nunca debilite
// datos reales.
func UseFastPasswordsInTests() {
	if !testing.Testing() {
		panic("crypto: UseFastPasswordsInTests solo se puede usar en pruebas")
	}
	workFactor = 10
}

func passwordRecipient(password string) (*age.ScryptRecipient, error) {
	if password == "" {
		return nil, domain.ErrEmptyPassword
	}
	r, err := age.NewScryptRecipient(password)
	if err != nil {
		return nil, fmt.Errorf("preparar contraseña: %w", err)
	}
	r.SetWorkFactor(workFactor)
	return r, nil
}

func passwordIdentity(password string) (*age.ScryptIdentity, error) {
	if password == "" {
		return nil, domain.ErrEmptyPassword
	}
	i, err := age.NewScryptIdentity(password)
	if err != nil {
		return nil, fmt.Errorf("preparar contraseña: %w", err)
	}
	i.SetMaxWorkFactor(maxWorkFactor)
	return i, nil
}

// IsPasswordProtected indica si un archivo age se abre con contraseña. Solo lee
// la cabecera.
func IsPasswordProtected(src io.Reader) (bool, error) {
	in := &trackedReader{r: src}
	header, err := age.ExtractHeader(in)
	if in.err != nil {
		return false, fmt.Errorf("leer cabecera: %w", in.err)
	}
	if err != nil {
		return false, fmt.Errorf("%w: %w", domain.ErrCorrupted, err)
	}
	return bytes.Contains(header, []byte("\n-> scrypt ")), nil
}
