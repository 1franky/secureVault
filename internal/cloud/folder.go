package cloud

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

// Store guarda copias de Vaults.
type Store interface {
	List(ctx context.Context) ([]Vault, error)
	Find(ctx context.Context, name string) (Vault, error)
	Upload(ctx context.Context, dir string, replace bool) (UploadReport, error)
	Download(ctx context.Context, v Vault, dst string) error
	// State describe la copia llamada name.
	State(ctx context.Context, name string) (State, error)
	// Refresh actualiza la copia de dir o la crea si no existe. A diferencia de Upload,
	// no vuelve a leer lo que ya estaba copiado y no cambió.
	Refresh(ctx context.Context, dir string) (UploadReport, error)
}

// State es el estado de una copia.
type State struct {
	Exists   bool
	Complete bool
	// Fingerprint coincide con vault.Fingerprint del Vault copiado. Está vacía si no se
	// puede determinar.
	Fingerprint string
}

// Open devuelve el almacén de copias de folder, o Google Drive si está vacío.
func Open(ctx context.Context, folder string) (Store, error) {
	if folder == "" {
		return Connect(ctx)
	}
	folder, err := filepath.Abs(folder)
	return Folder(folder), err
}

// Folder guarda las copias en una carpeta local, que otro programa puede sincronizar
// con iCloud Drive, Proton Drive u otro servicio. Cada copia es un Vault normal y a su
// lado hay un índice que permite saber si ya llegó completa.
type Folder string

const (
	indexExt     = ".copia.json"
	indexVersion = 1
	maxIndex     = 64 << 20
)

type index struct {
	Version int         `json:"version"`
	Created time.Time   `json:"created"`
	Files   []indexFile `json:"files"`
}

type indexFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Place es una carpeta sincronizada que existe en este equipo.
type Place struct{ Name, Path string }

// Places busca las carpetas de iCloud Drive y Proton Drive. Path es una subcarpeta
// SecureVault, que se crea con la primera copia.
func Places() []Place {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	patterns := []Place{}
	switch runtime.GOOS {
	case "darwin":
		patterns = []Place{
			{"iCloud Drive", "Library/Mobile Documents/com~apple~CloudDocs"},
			{"Proton Drive", "Library/CloudStorage/ProtonDrive-*"},
		}
	case "windows":
		patterns = []Place{
			{"iCloud Drive", "iCloudDrive"},
			{"Proton Drive", "Proton Drive/*/My files"},
		}
	}
	var found []Place
	for _, p := range patterns {
		matches, _ := filepath.Glob(filepath.Join(home, filepath.FromSlash(p.Path)))
		for _, m := range matches {
			if info, err := os.Stat(m); err == nil && info.IsDir() {
				found = append(found, Place{p.Name, filepath.Join(m, rootName)})
			}
		}
	}
	return found
}

// List devuelve las copias de la carpeta, ordenadas por nombre. Una copia incompleta
// puede ser un intento interrumpido o estar todavía sincronizándose.
func (d Folder) List(context.Context) ([]Vault, error) {
	entries, err := os.ReadDir(string(d))
	if errors.Is(err, fs.ErrNotExist) {
		// Aún no se ha guardado la primera copia.
		if _, err := os.Stat(filepath.Dir(string(d))); err != nil {
			return nil, fmt.Errorf("abrir carpeta de copias: %w", err)
		}
		return []Vault{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("abrir carpeta de copias: %w", err)
	}
	list := []Vault{}
	for _, e := range entries {
		dir := filepath.Join(string(d), e.Name())
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || !vault.IsVault(dir) {
			continue
		}
		v := Vault{Name: e.Name()}
		if idx, err := readIndex(dir); err == nil {
			v.Created = idx.Created
			if idx.check(dir) == nil {
				v.Complete, v.Files = true, len(idx.Files)
				for _, f := range idx.Files {
					v.Bytes += f.Size
				}
			}
		}
		list = append(list, v)
	}
	return list, nil
}

// Find busca una copia completa. Admite el nombre sin la extensión.
func (d Folder) Find(ctx context.Context, name string) (Vault, error) {
	all, err := d.List(ctx)
	if err != nil {
		return Vault{}, err
	}
	for _, want := range []string{name, name + ".svault"} {
		for _, v := range all {
			if v.Name != want {
				continue
			}
			if !v.Complete {
				return Vault{}, fmt.Errorf("%q: %w", want, domain.ErrCopyIncomplete)
			}
			return v, nil
		}
	}
	return Vault{}, fmt.Errorf("%q: %w", name, domain.ErrCloudNotFound)
}

// Upload copia el Vault de dir sin abrirlo. Si ya hay una copia completa con ese
// nombre, devuelve ErrDestinationExists salvo que replace sea true.
//
// Al reemplazar una copia del mismo Vault solo se escribe lo que cambió, en un orden
// que la mantiene utilizable si se interrumpe. Si no se puede demostrar que es el mismo
// Vault, la copia anterior se conserva con otro nombre.
func (d Folder) Upload(ctx context.Context, dir string, replace bool) (UploadReport, error) {
	return d.upload(ctx, dir, replace, nil)
}

// Refresh cumple Store.
func (d Folder) Refresh(ctx context.Context, dir string) (UploadReport, error) {
	known := map[string]indexFile{}
	if idx, err := readIndex(filepath.Join(string(d), filepath.Base(dir))); err == nil {
		for _, f := range idx.Files {
			if vault.IsObject(f.Path) {
				known[f.Path] = f
			}
		}
	}
	return d.upload(ctx, dir, true, known)
}

// State cumple Store.
func (d Folder) State(_ context.Context, name string) (State, error) {
	dir := filepath.Join(string(d), name)
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	} else if err != nil {
		return State{}, err
	}
	s := State{Exists: true}
	if !vault.IsVault(dir) {
		return s, nil
	}
	var err error
	if s.Fingerprint, err = vault.Fingerprint(dir); err != nil {
		return s, err
	}
	idx, err := readIndex(dir)
	s.Complete = err == nil && idx.check(dir) == nil
	return s, nil
}

// upload copia dir. known contiene los objetos de la copia que no hace falta releer.
func (d Folder) upload(ctx context.Context, dir string, replace bool, known map[string]indexFile) (UploadReport, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return UploadReport{}, err
	}
	report := UploadReport{Name: filepath.Base(dir)}
	dst := filepath.Join(string(d), report.Name)
	err = vault.Export(dir, func(list []vault.File) error {
		if err := d.prepare(dir, dst); err != nil {
			return err
		}
		report.Files = len(list)
		for _, f := range list {
			report.Bytes += f.Size
		}
		same, err := d.checkExisting(ctx, dir, dst, replace)
		if err != nil {
			return err
		}
		if same {
			return vault.Export(dst, func(old []vault.File) error {
				report.Resumed, err = update(ctx, dir, dst, list, old, known)
				return err
			})
		}
		if _, err := os.Lstat(dst); err == nil {
			if report.Kept, err = setAside(dst); err != nil {
				return err
			}
		}
		if err := create(ctx, dir, dst, list); err != nil {
			if report.Kept != "" {
				err = errors.Join(err, restoreAside(filepath.Join(string(d), report.Kept), dst))
			}
			return err
		}
		return nil
	})
	return report, err
}

// prepare crea la carpeta de copias si falta y rechaza las que forman parte del
// propio Vault.
func (d Folder) prepare(dir, dst string) error {
	source, err := os.Stat(dir)
	if err != nil {
		return err
	}
	for p := string(d); ; p = filepath.Dir(p) {
		if info, err := os.Stat(p); err == nil && os.SameFile(source, info) {
			return fmt.Errorf("la carpeta de copias está dentro del Vault: %w", domain.ErrUnsafePath)
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	if info, err := os.Stat(dst); err == nil && os.SameFile(source, info) {
		return fmt.Errorf("%s: %w", dst, domain.ErrSameFile)
	}
	// Solo un nivel: una ruta mal escrita no debe crear carpetas.
	if err := os.Mkdir(string(d), 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("crear carpeta de copias: %w", err)
	}
	return nil
}

// checkExisting indica si en dst hay una copia de este mismo Vault. Nunca acepta
// reemplazar algo que no sea un Vault.
func (d Folder) checkExisting(ctx context.Context, dir, dst string, replace bool) (same bool, err error) {
	info, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	exists := fmt.Errorf("%s: %w", dst, domain.ErrDestinationExists)
	if !info.IsDir() || !vault.IsVault(dst) {
		return false, exists
	}
	// La clave protegida se cifra con aleatoriedad: dos Vaults nunca comparten una.
	for _, name := range []string{"keys/identity.age", "keys/password.age"} {
		a, errA := hashFile(ctx, filepath.Join(dir, filepath.FromSlash(name)))
		b, errB := hashFile(ctx, filepath.Join(dst, filepath.FromSlash(name)))
		same = same || errA == nil && errB == nil && a == b
	}
	idx, err := readIndex(dst)
	complete := err == nil && idx.check(dst) == nil
	if !replace && (complete || !same) {
		return false, exists
	}
	return same, nil
}

func create(ctx context.Context, dir, dst string, list []vault.File) error {
	idx := newIndex(list)
	if err := files.WriteDir(ctx, dst, func(tmp string) error {
		for _, name := range []string{"keys", "objects"} {
			if err := os.Mkdir(filepath.Join(tmp, name), 0o700); err != nil {
				return fmt.Errorf("crear copia: %w", err)
			}
		}
		_, err := copyFiles(ctx, dir, tmp, idx.Files)
		return err
	}); err != nil {
		return err
	}
	return idx.write(ctx, dst)
}

// update deja en dst el contenido de dir y devuelve cuántos archivos ya estaban. El
// manifiesto se cambia cuando sus objetos ya están, y lo que sobra se elimina después:
// en todo momento hay un Vault válido.
func update(ctx context.Context, dir, dst string, list, old []vault.File, known map[string]indexFile) (int, error) {
	idx := newIndex(list)
	kept := 0
	for _, step := range []func(string) bool{
		vault.IsObject,
		func(p string) bool { return strings.HasPrefix(p, "keys/") },
		func(p string) bool { return !strings.Contains(p, "/") },
	} {
		var group []*indexFile
		for i := range idx.Files {
			if step(idx.Files[i].Path) {
				group = append(group, &idx.Files[i])
			}
		}
		n, err := copyGroup(ctx, dir, dst, group, known)
		if err != nil {
			return 0, err
		}
		kept += n
	}
	for _, f := range old {
		if !slices.ContainsFunc(list, func(l vault.File) bool { return l.Path == f.Path }) {
			if err := os.Remove(filepath.Join(dst, filepath.FromSlash(f.Path))); err != nil {
				return 0, fmt.Errorf("eliminar archivo sobrante de la copia: %w", err)
			}
		}
	}
	return kept, idx.write(ctx, dst)
}

func copyFiles(ctx context.Context, dir, dst string, list []indexFile) (int, error) {
	group := make([]*indexFile, len(list))
	for i := range list {
		group[i] = &list[i]
	}
	return copyGroup(ctx, dir, dst, group, nil)
}

// copyGroup copia los archivos que falten en dst, anota sus sumas y devuelve cuántos ya
// estaban.
func copyGroup(ctx context.Context, dir, dst string, list []*indexFile, known map[string]indexFile) (int, error) {
	report := reporter(ctx)
	ctx = files.WithProgress(ctx, func(n int) { report(int64(n)) })
	var mu sync.Mutex
	kept := 0
	err := parallel(ctx, list, func(ctx context.Context, f *indexFile) error {
		from, to := filepath.Join(dir, filepath.FromSlash(f.Path)), filepath.Join(dst, filepath.FromSlash(f.Path))
		if info, err := os.Lstat(to); err == nil && info.Mode().IsRegular() && info.Size() == f.Size {
			sum := ""
			if k, ok := known[f.Path]; ok && k.Size == f.Size {
				sum = k.SHA256
			} else if a, err := hashFile(ctx, from); err == nil {
				// Se lee la copia existente para reparar también la que esté dañada.
				if b, err := hashFile(ctx, to); err == nil && a == b {
					sum = a
				}
			}
			if sum != "" {
				f.SHA256 = sum
				report(f.Size)
				mu.Lock()
				kept++
				mu.Unlock()
				return nil
			}
		}
		sum, err := copyFile(ctx, from, to)
		if err != nil {
			return fmt.Errorf("copiar %s: %w", f.Path, err)
		}
		f.SHA256 = sum
		return nil
	})
	return kept, err
}

func copyFile(ctx context.Context, from, to string) (sum string, err error) {
	in, err := files.Open(from)
	if err != nil {
		return "", err
	}
	defer func() { _ = in.Close() }()
	h := sha256.New()
	err = files.Write(ctx, to, true, func(w io.Writer) error {
		_, err := io.Copy(io.MultiWriter(w, h), files.ContextReader(ctx, in))
		return err
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

func hashFile(ctx context.Context, path string) (string, error) {
	f, err := files.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	return hash(ctx, f)
}

// setAside cambia el nombre de una copia que no se puede actualizar.
func setAside(dst string) (string, error) {
	name := strings.TrimSuffix(filepath.Base(dst), ".svault") + time.Now().Format(" (anterior 2006-01-02 15.04.05)") + ".svault"
	return name, moveCopy(dst, filepath.Join(filepath.Dir(dst), name))
}

func restoreAside(kept, dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return nil // La copia nueva llegó a su sitio.
	}
	return moveCopy(kept, dst)
}

func moveCopy(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("conservar la copia anterior: %w", err)
	}
	if err := os.Rename(from+indexExt, to+indexExt); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("conservar la copia anterior: %w", err)
	}
	return nil
}

// Download recupera una copia en dst, que no debe existir y solo aparece si todo
// coincide con el índice.
func (d Folder) Download(ctx context.Context, v Vault, dst string) error {
	src := filepath.Join(string(d), v.Name)
	return vault.Export(src, func([]vault.File) error {
		idx, err := readIndex(src)
		if err != nil {
			return err
		}
		if err := idx.check(src); err != nil {
			return err
		}
		want := slices.Clone(idx.Files)
		return files.WriteDir(ctx, dst, func(tmp string) error {
			for _, name := range []string{"keys", "objects"} {
				if err := os.Mkdir(filepath.Join(tmp, name), 0o700); err != nil {
					return fmt.Errorf("crear Vault: %w", err)
				}
			}
			if _, err := copyFiles(ctx, src, tmp, idx.Files); err != nil {
				return err
			}
			for i, f := range idx.Files {
				if f.SHA256 != want[i].SHA256 {
					return fmt.Errorf("%s no coincide con la suma de comprobación: %w", f.Path, domain.ErrCorrupted)
				}
			}
			return nil
		})
	})
}

func newIndex(list []vault.File) *index {
	idx := &index{Version: indexVersion, Created: time.Now().UTC().Truncate(time.Second)}
	for _, f := range list {
		idx.Files = append(idx.Files, indexFile{Path: f.Path, Size: f.Size})
	}
	return idx
}

func readIndex(dir string) (*index, error) {
	f, err := files.Open(dir + indexExt)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("falta el índice de la copia: %w", domain.ErrCopyIncomplete)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var idx index
	if err := json.NewDecoder(io.LimitReader(f, maxIndex)).Decode(&idx); err != nil {
		return nil, fmt.Errorf("índice de la copia no válido: %w", domain.ErrCopyIncomplete)
	}
	if idx.Version != indexVersion {
		return nil, fmt.Errorf("índice de la copia: %w", domain.ErrUnsupportedVersion)
	}
	return &idx, nil
}

// check comprueba que en dir están exactamente los archivos del índice, sin leerlos.
func (idx *index) check(dir string) error {
	list, err := vault.Files(dir)
	if err != nil {
		return err
	}
	sizes := map[string]int64{}
	for _, f := range list {
		sizes[f.Path] = f.Size
	}
	for _, f := range idx.Files {
		if size, ok := sizes[f.Path]; !ok || size != f.Size {
			return fmt.Errorf("%s: %w", f.Path, domain.ErrCopyIncomplete)
		}
		delete(sizes, f.Path)
	}
	if len(sizes) > 0 {
		return domain.ErrCopyIncomplete
	}
	return nil
}

func (idx *index) write(ctx context.Context, dir string) error {
	return files.Write(ctx, dir+indexExt, true, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(idx)
	})
}
