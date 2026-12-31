package application

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

// EncryptToVaultRequest describe el cifrado de un archivo o carpeta en un Vault
// nuevo. Las credenciales deben ser las que exige Mode.
type EncryptToVaultRequest struct {
	Source, Destination string
	Mode                domain.Mode
	Recipient           *crypto.Recipient
	Password            string
}

// EncryptToVault crea un Vault con el contenido de Source. Si falla, no deja un
// Vault a medias.
func EncryptToVault(ctx context.Context, req EncryptToVaultRequest) (vault.AddReport, error) {
	v, err := vault.Create(ctx, req.Destination, req.Mode, req.Recipient, req.Password)
	if err != nil {
		return vault.AddReport{}, err
	}
	report, err := v.Add(ctx, req.Source, false)
	if err != nil {
		// Create garantiza que el directorio no existía antes.
		_ = os.RemoveAll(req.Destination)
		return vault.AddReport{}, err
	}
	return report, nil
}

// VerifyFile comprueba que un archivo cifrado se puede recuperar completo, sin
// escribir su contenido. Debe indicarse identity o password, pero no ambos.
func VerifyFile(ctx context.Context, path string, identity *crypto.Identity, password string) error {
	if (identity != nil) == (password != "") {
		return domain.ErrCredentialMismatch
	}
	f, err := files.Open(path)
	if err != nil {
		return fmt.Errorf("abrir archivo: %w", err)
	}
	defer func() { _ = f.Close() }()
	r := files.ContextReader(ctx, f)
	if identity != nil {
		return crypto.DecryptWithIdentity(io.Discard, r, identity)
	}
	return crypto.DecryptWithPassword(io.Discard, r, password)
}
