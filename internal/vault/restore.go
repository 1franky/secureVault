package vault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

// Restore descifra todo el Vault en dst, que no debe existir. El directorio solo
// aparece si se recuperó todo el contenido.
//
// Recupera fechas y permiso de ejecución; los archivos quedan accesibles solo
// para el usuario.
func (v *Vault) Restore(ctx context.Context, dst string) error {
	// Se validan todas las rutas antes de escribir nada.
	entries := v.manifest.Entries
	local := make([]string, len(entries))
	for i, e := range entries {
		p, err := filepath.Localize(e.Path)
		if err != nil {
			return fmt.Errorf("%q: %w", e.Path, domain.ErrUnsafePath)
		}
		local[i] = p
	}
	return files.WriteDir(ctx, dst, func(tmp string) error {
		// El directorio es nuevo y nunca se crean enlaces en él, así que ninguna
		// ruta validada puede salir de aquí.
		for i, e := range entries {
			target := filepath.Join(tmp, local[i])
			if err := v.restoreEntry(ctx, e, target); err != nil {
				return fmt.Errorf("%s: %w", e.Path, err)
			}
		}
		// Crear contenido cambia la fecha del directorio: se ajusta al final.
		for i, e := range slices.Backward(entries) {
			if e.IsDir() {
				if err := os.Chtimes(filepath.Join(tmp, local[i]), e.Modified, e.Modified); err != nil {
					return fmt.Errorf("%s: %w", e.Path, err)
				}
			}
		}
		return nil
	})
}

func (v *Vault) restoreEntry(ctx context.Context, e Entry, target string) error {
	if e.IsDir() {
		return os.Mkdir(target, 0o700)
	}
	object := objectPath(v.dir, e.Object)
	if err := objectExists(object); err != nil {
		return err
	}
	err := files.Process(ctx, object, target, false, func(w io.Writer, r io.Reader) error {
		return v.decryptObject(w, r, e)
	})
	if err != nil {
		return err
	}
	if e.Executable {
		if err := os.Chmod(target, 0o700); err != nil {
			return err
		}
	}
	return os.Chtimes(target, e.Modified, e.Modified)
}

func objectExists(object string) error {
	_, err := os.Stat(object)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("falta el objeto cifrado: %w", domain.ErrCorrupted)
	}
	return err
}

// decryptObject descifra un objeto y comprueba que es el que indica el manifiesto.
func (v *Vault) decryptObject(w io.Writer, r io.Reader, e Entry) error {
	hash := sha256.New()
	err := crypto.DecryptWithIdentity(io.MultiWriter(w, hash), r, v.key)
	if errors.Is(err, domain.ErrInvalidCredential) {
		return fmt.Errorf("el objeto no pertenece a este Vault: %w", domain.ErrCorrupted)
	}
	if err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != e.SHA256 {
		return fmt.Errorf("el objeto no corresponde a esta ruta: %w", domain.ErrCorrupted)
	}
	return nil
}

// VerifyReport es el resultado de Verify.
type VerifyReport struct {
	// Files es el número de archivos recuperables.
	Files int
	// Damaged contiene las rutas que faltan o están dañadas.
	Damaged []string
	// Unreferenced cuenta los restos de operaciones interrumpidas. No afectan a
	// los datos; véase Clean.
	Unreferenced int
}

// Verify descifra todo el contenido sin escribirlo y comprueba que coincide con
// el manifiesto. Los archivos dañados aparecen en el informe; el error indica que
// la verificación no pudo completarse.
//
// No detecta que el Vault completo se haya sustituido por una versión anterior.
func (v *Vault) Verify(ctx context.Context) (VerifyReport, error) {
	var report VerifyReport
	for _, e := range v.manifest.Entries {
		if e.IsDir() {
			continue
		}
		err := v.verifyObject(ctx, e)
		switch {
		case err == nil:
			report.Files++
		case errors.Is(err, domain.ErrCorrupted):
			report.Damaged = append(report.Damaged, e.Path)
		default:
			return report, fmt.Errorf("%s: %w", e.Path, err)
		}
	}
	names, err := v.unreferenced()
	report.Unreferenced = len(names)
	return report, err
}

func (v *Vault) verifyObject(ctx context.Context, e Entry) error {
	object := objectPath(v.dir, e.Object)
	if err := objectExists(object); err != nil {
		return err
	}
	f, err := files.Open(object)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	return v.decryptObject(io.Discard, files.ContextReader(ctx, f), e)
}
