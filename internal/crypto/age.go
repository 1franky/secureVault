// Package crypto cifra y descifra flujos de datos con age. No implementa
// criptografía propia.
package crypto

import (
	"errors"
	"fmt"
	"io"

	"filippo.io/age"

	"github.com/1franky/secureVault/internal/domain"
)

// EncryptToRecipient cifra src en dst para un destinatario público. Si devuelve
// un error, lo escrito en dst está incompleto y debe descartarse.
func EncryptToRecipient(dst io.Writer, src io.Reader, recipient *Recipient) error {
	return encrypt(dst, src, recipient.recipient)
}

// EncryptWithPassword cifra src en dst con una contraseña. Si devuelve un error,
// lo escrito en dst está incompleto y debe descartarse.
func EncryptWithPassword(dst io.Writer, src io.Reader, password string) error {
	r, err := passwordRecipient(password)
	if err != nil {
		return err
	}
	return encrypt(dst, src, r)
}

// DecryptWithIdentity descifra src en dst con una identidad.
//
// Los datos se escriben a medida que se autentican, pero un archivo truncado
// solo se detecta al final: el contenido de dst no es válido hasta que la
// función devuelve nil.
func DecryptWithIdentity(dst io.Writer, src io.Reader, identity *Identity) error {
	return decrypt(dst, src, identity.identity)
}

// DecryptWithPassword descifra src en dst con una contraseña. El contenido de
// dst no es válido hasta que la función devuelve nil; véase DecryptWithIdentity.
func DecryptWithPassword(dst io.Writer, src io.Reader, password string) error {
	i, err := passwordIdentity(password)
	if err != nil {
		return err
	}
	return decrypt(dst, src, i)
}

func encrypt(dst io.Writer, src io.Reader, recipient age.Recipient) error {
	w, err := age.Encrypt(dst, recipient)
	if err != nil {
		return fmt.Errorf("iniciar cifrado: %w", err)
	}
	if _, err := io.Copy(w, src); err != nil {
		return fmt.Errorf("cifrar datos: %w", err)
	}
	// Close escribe el último bloque; sin él, el archivo queda truncado.
	if err := w.Close(); err != nil {
		return fmt.Errorf("finalizar cifrado: %w", err)
	}
	return nil
}

func decrypt(dst io.Writer, src io.Reader, identity age.Identity) error {
	in := &trackedReader{r: src}
	out := &trackedWriter{w: dst}

	r, err := age.Decrypt(in, identity)
	if err == nil {
		_, err = io.Copy(out, r)
	}

	var noMatch *age.NoIdentityMatchError
	switch {
	case err == nil:
		return nil
	case in.err != nil:
		return fmt.Errorf("leer datos cifrados: %w", in.err)
	case out.err != nil:
		return fmt.Errorf("escribir datos descifrados: %w", out.err)
	case errors.As(err, &noMatch):
		return domain.ErrInvalidCredential
	default:
		return fmt.Errorf("%w: %w", domain.ErrCorrupted, err)
	}
}

// trackedReader y trackedWriter recuerdan los errores de E/S para no
// confundirlos con datos cifrados dañados.
type trackedReader struct {
	r   io.Reader
	err error
}

func (t *trackedReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && err != io.EOF {
		t.err = err
	}
	return n, err
}

type trackedWriter struct {
	w   io.Writer
	err error
}

func (t *trackedWriter) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		t.err = err
	}
	return n, err
}
