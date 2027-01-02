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
		err := parallel(ctx, func(send func(int) error) error {
			// Cada directorio precede a su contenido: ya existe al enviar sus archivos.
			for i, e := range entries {
				if !e.IsDir() {
					if err := send(i); err != nil {
						return err
					}
				} else if err := os.Mkdir(filepath.Join(tmp, local[i]), 0o700); err != nil {
					return fmt.Errorf("%s: %w", e.Path, err)
				}
			}
			return nil
		}, func(ctx context.Context, i int) error {
			if err := v.restoreFile(ctx, entries[i], filepath.Join(tmp, local[i])); err != nil {
				return fmt.Errorf("%s: %w", entries[i].Path, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		// Crear contenido cambia la fecha del directorio: se ajusta al final.
		dirs := []string{tmp}
		file := ""
		for i, e := range slices.Backward(entries) {
			if e.IsDir() {
				dir := filepath.Join(tmp, local[i])
				if err := os.Chtimes(dir, e.Modified, e.Modified); err != nil {
					return fmt.Errorf("%s: %w", e.Path, err)
				}
				dirs = append(dirs, dir)
			} else {
				file = filepath.Join(tmp, local[i])
			}
		}
		if file == "" {
			return nil
		}
		// Todo debe estar en el disco antes de que el destino sea visible.
		return commit(dirs, file)
	})
}

func (v *Vault) restoreFile(ctx context.Context, e Entry, target string) error {
	object := objectPath(v.dir, e.Object)
	if err := objectExists(object); err != nil {
		return err
	}
	err := files.ProcessDeferred(ctx, object, target, false, func(w io.Writer, r io.Reader) error {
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
	entries := v.manifest.Entries
	damaged := make([]bool, len(entries))
	err := parallel(ctx, func(send func(int) error) error {
		for i, e := range entries {
			if !e.IsDir() {
				if err := send(i); err != nil {
					return err
				}
			}
		}
		return nil
	}, func(ctx context.Context, i int) error {
		err := v.verifyObject(ctx, entries[i])
		damaged[i] = errors.Is(err, domain.ErrCorrupted)
		if err != nil && !damaged[i] {
			return fmt.Errorf("%s: %w", entries[i].Path, err)
		}
		return nil
	})
	if err != nil {
		return report, err
	}
	for i, e := range entries {
		switch {
		case damaged[i]:
			report.Damaged = append(report.Damaged, e.Path)
		case !e.IsDir():
			report.Files++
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
