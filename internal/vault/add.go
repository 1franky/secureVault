package vault

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

// AddReport resume lo que hizo Add.
type AddReport struct {
	Files int
	Bytes int64
	// Skipped contiene los enlaces simbólicos y archivos especiales, que no se
	// guardan. Quien llame debe mostrarlos al usuario.
	Skipped []string
}

// Add cifra un archivo o una carpeta completa y lo añade al Vault con su nombre.
// Se añade todo o nada: ante cualquier error, el Vault queda como estaba.
func (v *Vault) Add(ctx context.Context, source string) (AddReport, error) {
	abs, err := filepath.Abs(source)
	if err != nil {
		return AddReport{}, fmt.Errorf("origen: %w", err)
	}
	// Solo se sigue un enlace si es el origen que eligió el usuario.
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return AddReport{}, fmt.Errorf("origen: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return AddReport{}, fmt.Errorf("origen: %w", err)
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return AddReport{}, fmt.Errorf("%s: %w", source, domain.ErrNotRegularFile)
	}
	name := filepath.Base(abs)

	var report AddReport
	err = v.update(func() error {
		for _, e := range v.manifest.Entries {
			if e.Path == name {
				return fmt.Errorf("%q: %w", name, domain.ErrEntryExists)
			}
		}
		a := adder{ctx: ctx, vault: v, root: root, name: name}
		if err := a.run(); err != nil {
			a.discard()
			return err
		}
		next := *v.manifest
		next.Entries = append(v.Entries(), a.entries...)
		// Los objetos ya están en disco; este paso los hace visibles de una vez.
		if err := writeManifest(ctx, v.dir, v.key, &next, true); err != nil {
			a.discard()
			return err
		}
		v.manifest = &next
		report = a.report
		return nil
	})
	return report, err
}

type adder struct {
	ctx        context.Context
	vault      *Vault
	root, name string
	entries    []Entry
	report     AddReport
}

func (a *adder) run() error {
	vaultInfo, err := os.Stat(a.vault.dir)
	if err != nil {
		return fmt.Errorf("abrir Vault: %w", err)
	}
	return filepath.WalkDir(a.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("recorrer origen: %w", err)
		}
		if err := a.ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(a.root, p)
		if err != nil {
			return fmt.Errorf("recorrer origen: %w", err)
		}
		entryPath := path.Join(a.name, filepath.ToSlash(rel))
		if !d.IsDir() && !d.Type().IsRegular() {
			a.report.Skipped = append(a.report.Skipped, entryPath)
			return nil
		}
		if !fs.ValidPath(entryPath) {
			return fmt.Errorf("%q: %w", p, domain.ErrUnsafePath)
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("recorrer origen: %w", err)
		}
		if d.IsDir() {
			if os.SameFile(info, vaultInfo) {
				return domain.ErrVaultInSource
			}
			a.entries = append(a.entries, Entry{Path: entryPath, Type: typeDir, Modified: info.ModTime().UTC()})
			return nil
		}
		return a.addFile(p, entryPath, info)
	})
}

func (a *adder) addFile(src, entryPath string, info fs.FileInfo) error {
	e := Entry{
		Path:       entryPath,
		Type:       typeFile,
		Modified:   info.ModTime().UTC(),
		Object:     newID(),
		Executable: info.Mode().Perm()&0o100 != 0,
	}
	hash := sha256.New()
	err := files.Process(a.ctx, src, objectPath(a.vault.dir, e.Object), false, func(w io.Writer, r io.Reader) error {
		counted := &countingReader{r: io.TeeReader(r, hash)}
		err := crypto.EncryptToRecipient(w, counted, a.vault.key.Recipient())
		e.Size = counted.n
		return err
	})
	if err != nil {
		return fmt.Errorf("%s: %w", entryPath, err)
	}
	e.SHA256 = hex.EncodeToString(hash.Sum(nil))
	a.entries = append(a.entries, e)
	a.report.Files++
	a.report.Bytes += e.Size
	return nil
}

// discard elimina los objetos creados. Si alguno no se puede borrar, queda sin
// referencia y no afecta al Vault.
func (a *adder) discard() {
	for _, e := range a.entries {
		if !e.IsDir() {
			_ = os.Remove(objectPath(a.vault.dir, e.Object))
		}
	}
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}
