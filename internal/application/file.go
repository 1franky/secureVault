// Package application contiene los casos de uso que comparten la CLI y la
// aplicación de escritorio.
package application

import (
	"context"
	"io"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

// EncryptFileRequest describe el cifrado de un archivo individual. Debe indicar
// Recipient o Password, pero no ambos: el modo both requiere un Vault.
type EncryptFileRequest struct {
	Source, Destination string
	Overwrite           bool
	Recipient           *crypto.Recipient
	Password            string
}

// EncryptFile cifra un archivo y conserva el original.
func EncryptFile(ctx context.Context, req EncryptFileRequest) error {
	if (req.Recipient != nil) == (req.Password != "") {
		return domain.ErrCredentialMismatch
	}
	return files.Process(ctx, req.Source, req.Destination, req.Overwrite, func(w io.Writer, r io.Reader) error {
		if req.Recipient != nil {
			return crypto.EncryptToRecipient(w, r, req.Recipient)
		}
		return crypto.EncryptWithPassword(w, r, req.Password)
	})
}

// DecryptFileRequest describe el descifrado de un archivo individual. Debe
// indicar Identity o Password, pero no ambos.
type DecryptFileRequest struct {
	Source, Destination string
	Overwrite           bool
	Identity            *crypto.Identity
	Password            string
}

// DecryptFile descifra un archivo. El destino solo aparece si todo el contenido
// es auténtico.
func DecryptFile(ctx context.Context, req DecryptFileRequest) error {
	if (req.Identity != nil) == (req.Password != "") {
		return domain.ErrCredentialMismatch
	}
	return files.Process(ctx, req.Source, req.Destination, req.Overwrite, func(w io.Writer, r io.Reader) error {
		if req.Identity != nil {
			return crypto.DecryptWithIdentity(w, r, req.Identity)
		}
		return crypto.DecryptWithPassword(w, r, req.Password)
	})
}
