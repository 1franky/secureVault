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
	"slices"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

// commit es variable solo para las pruebas.
var commit = files.Commit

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
//
// Si ya contiene un elemento con ese nombre devuelve ErrEntryExists, salvo que
// replace sea true: entonces lo sustituye por completo.
func (v *Vault) Add(ctx context.Context, source string, replace bool) (AddReport, error) {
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
		kept, old := v.split(name)
		if len(old) > 0 && !replace {
			return fmt.Errorf("%q: %w", name, domain.ErrEntryExists)
		}
		a := adder{vault: v, root: root, name: name}
		err := a.run(ctx)
		added := a.added()
		if err != nil {
			v.removeObjects(added)
			return err
		}
		next := *v.manifest
		next.Entries = append(kept, added...)
		// El manifiesto no debe llegar al disco antes que los objetos que nombra.
		if i := slices.IndexFunc(added, func(e Entry) bool { return !e.IsDir() }); i >= 0 {
			if err := commit([]string{filepath.Join(v.dir, objectsDir)}, objectPath(v.dir, added[i].Object)); err != nil {
				v.removeObjects(added)
				return err
			}
		}
		// Este paso los hace visibles de una vez.
		if err := writeManifest(ctx, v.dir, v.key, &next, true); err != nil {
			v.removeObjects(added)
			return err
		}
		v.manifest = &next
		v.removeObjects(old)
		report.Skipped = a.skipped
		for _, e := range added {
			if !e.IsDir() {
				report.Files++
				report.Bytes += e.Size
			}
		}
		return nil
	})
	return report, err
}

type adder struct {
	vault      *Vault
	root, name string
	// entries sigue el orden del recorrido. Cada archivo lo completa el trabajador
	// que lo cifra.
	entries []*Entry
	skipped []string
}

type addJob struct {
	src   string
	entry *Entry
}

func (a *adder) added() []Entry {
	list := make([]Entry, len(a.entries))
	for i, e := range a.entries {
		list[i] = *e
	}
	return list
}

// run recorre el origen mientras cifra a la vez los archivos que encuentra.
func (a *adder) run(ctx context.Context) error {
	vaultInfo, err := os.Stat(a.vault.dir)
	if err != nil {
		return fmt.Errorf("abrir Vault: %w", err)
	}
	return parallel(ctx, func(send func(addJob) error) error {
		return a.walk(ctx, vaultInfo, send)
	}, a.addFile)
}

func (a *adder) walk(ctx context.Context, vaultInfo fs.FileInfo, send func(addJob) error) error {
	return filepath.WalkDir(a.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("recorrer origen: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(a.root, p)
		if err != nil {
			return fmt.Errorf("recorrer origen: %w", err)
		}
		entryPath := path.Join(a.name, filepath.ToSlash(rel))
		if !d.IsDir() && !d.Type().IsRegular() {
			a.skipped = append(a.skipped, entryPath)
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
			a.entries = append(a.entries, &Entry{Path: entryPath, Type: typeDir, Modified: info.ModTime().UTC()})
			return nil
		}
		e := &Entry{
			Path:       entryPath,
			Type:       typeFile,
			Modified:   info.ModTime().UTC(),
			Object:     newID(),
			Executable: info.Mode().Perm()&0o100 != 0,
		}
		a.entries = append(a.entries, e)
		return send(addJob{p, e})
	})
}

func (a *adder) addFile(ctx context.Context, job addJob) error {
	e := job.entry
	hash := sha256.New()
	err := files.ProcessDeferred(ctx, job.src, objectPath(a.vault.dir, e.Object), false, func(w io.Writer, r io.Reader) error {
		counted := &countingReader{r: io.TeeReader(r, hash)}
		err := crypto.EncryptToRecipient(w, counted, a.vault.key.Recipient())
		e.Size = counted.n
		return err
	})
	if err != nil {
		return fmt.Errorf("%s: %w", e.Path, err)
	}
	e.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return nil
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
