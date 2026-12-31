package cloud

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/vault"
)

// Propiedades que marcan las carpetas creadas por SecureVault. Una copia solo se
// puede descargar cuando su estado es stateComplete.
const (
	propKind  = "svKind"
	propState = "svState"
	propFiles = "svFiles"
	propBytes = "svBytes"

	kindRoot      = "root"
	kindVault     = "vault"
	stateComplete = "complete"

	rootName = "SecureVault"
	workers  = 4
)

// Vault es una copia guardada en la nube.
type Vault struct {
	Name    string
	Created time.Time
	// Complete es false si la subida se interrumpió; Files y Bytes son entonces 0.
	Complete bool
	Files    int
	Bytes    int64

	id string
}

// List devuelve la copia más reciente de cada Vault y las subidas interrumpidas.
func (c *Client) List(ctx context.Context) ([]Vault, error) {
	all, err := c.vaults(ctx)
	seen := map[string]bool{}
	return slices.DeleteFunc(all, func(v Vault) bool {
		key := v.Name + "/" + strconv.FormatBool(v.Complete)
		repeated := seen[key]
		seen[key] = true
		return repeated
	}), err
}

// vaults devuelve todas las copias, ordenadas por nombre y de nueva a antigua.
func (c *Client) vaults(ctx context.Context) ([]Vault, error) {
	folders, err := c.list(ctx, fmt.Sprintf("mimeType='%s' and appProperties has { key='%s' and value='%s' }", folderType, propKind, kindVault))
	if err != nil {
		return nil, err
	}
	list := []Vault{}
	for _, f := range folders {
		v := Vault{Name: f.Name, Created: f.Created, Complete: f.Properties[propState] == stateComplete, id: f.ID}
		if v.Complete {
			v.Files, _ = strconv.Atoi(f.Properties[propFiles])
			v.Bytes, _ = strconv.ParseInt(f.Properties[propBytes], 10, 64)
		}
		list = append(list, v)
	}
	slices.SortFunc(list, func(a, b Vault) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), b.Created.Compare(a.Created))
	})
	return list, nil
}

// Find busca una copia completa. Admite el nombre sin la extensión.
func (c *Client) Find(ctx context.Context, name string) (Vault, error) {
	all, err := c.vaults(ctx)
	if err != nil {
		return Vault{}, err
	}
	for _, want := range []string{name, name + ".svault"} {
		for _, v := range all {
			if v.Name == want && v.Complete {
				return v, nil
			}
		}
	}
	return Vault{}, fmt.Errorf("%q: %w", name, domain.ErrCloudNotFound)
}

// UploadReport resume una subida.
type UploadReport struct {
	Name  string
	Files int
	Bytes int64
	// Resumed cuenta los archivos que ya estaban en la copia.
	Resumed int
	// Kept es el nombre con que se conserva una copia anterior que no se actualizó.
	Kept string
}

// Upload sube el Vault de dir sin abrirlo. Si ya hay una copia con ese nombre,
// devuelve ErrDestinationExists salvo que replace sea true; entonces la anterior va
// a la papelera cuando la nueva está completa.
//
// Una subida interrumpida se retoma al repetir la operación.
func (c *Client) Upload(ctx context.Context, dir string, replace bool) (UploadReport, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return UploadReport{}, err
	}
	report := UploadReport{Name: filepath.Base(dir)}
	err = vault.Export(dir, func(list []vault.File) error {
		all, err := c.vaults(ctx)
		if err != nil {
			return err
		}
		var complete []Vault
		folder := ""
		for _, v := range all {
			switch {
			case v.Name != report.Name:
			case v.Complete:
				complete = append(complete, v)
			case folder == "":
				folder = v.id
			}
		}
		if len(complete) > 0 && !replace {
			return fmt.Errorf("%s en la nube: %w", report.Name, domain.ErrDestinationExists)
		}
		if folder == "" {
			root, err := c.root(ctx)
			if err != nil {
				return err
			}
			if folder, err = c.createFolder(ctx, report.Name, root, map[string]string{propKind: kindVault}); err != nil {
				return err
			}
		}
		// Lo que no cambió se copia dentro de Drive, sin volver a subirlo.
		previous := map[string][]remoteFile{}
		if len(complete) > 0 {
			if previous, _, err = c.children(ctx, complete[0].id); err != nil {
				return err
			}
		}
		if report.Resumed, err = c.fill(ctx, dir, folder, list, previous); err != nil {
			return err
		}
		report.Files = len(list)
		for _, f := range list {
			report.Bytes += f.Size
		}
		if err := c.patch(ctx, folder, map[string]any{"appProperties": map[string]string{
			propState: stateComplete, propFiles: strconv.Itoa(report.Files), propBytes: strconv.FormatInt(report.Bytes, 10),
		}}); err != nil {
			return err
		}
		for _, old := range complete {
			if err := c.trash(ctx, old.id); err != nil {
				return fmt.Errorf("la copia nueva está completa, pero la anterior no se pudo enviar a la papelera: %w", err)
			}
		}
		return nil
	})
	return report, err
}

// Refresh cumple Store.
func (c *Client) Refresh(ctx context.Context, dir string) (UploadReport, error) {
	return c.Upload(ctx, dir, true)
}

// State cumple Store. Las subidas interrumpidas no cuentan: Upload las retoma.
func (c *Client) State(ctx context.Context, name string) (State, error) {
	all, err := c.vaults(ctx)
	if err != nil {
		return State{}, err
	}
	for _, v := range all {
		if v.Name != name || !v.Complete {
			continue
		}
		sums := map[string]string{}
		top, err := c.list(ctx, "'"+v.id+"' in parents")
		if err != nil {
			return State{}, err
		}
		for _, f := range top {
			if f.MimeType != folderType {
				if vault.IsFormatFile(f.Name) {
					sums[f.Name] = f.SHA256
				}
				continue
			}
			if f.Name != "keys" {
				continue
			}
			keys, err := c.list(ctx, "'"+f.ID+"' in parents")
			if err != nil {
				return State{}, err
			}
			for _, k := range keys {
				if path := "keys/" + k.Name; vault.IsFormatFile(path) {
					sums[path] = k.SHA256
				}
			}
		}
		return State{Exists: true, Complete: true, Fingerprint: vault.FingerprintOf(sums)}, nil
	}
	return State{}, nil
}

func (c *Client) root(ctx context.Context) (string, error) {
	found, err := c.list(ctx, fmt.Sprintf("mimeType='%s' and appProperties has { key='%s' and value='%s' }", folderType, propKind, kindRoot))
	if err != nil {
		return "", err
	}
	if len(found) > 0 {
		return found[0].ID, nil
	}
	return c.createFolder(ctx, rootName, "", map[string]string{propKind: kindRoot})
}

// children devuelve el contenido de la carpeta de un Vault, por ruta, y sus
// subcarpetas. Puede haber varios archivos con el mismo nombre.
func (c *Client) children(ctx context.Context, folder string) (found map[string][]remoteFile, dirs map[string]string, err error) {
	found, dirs = map[string][]remoteFile{}, map[string]string{"": folder}
	for _, dir := range []string{"", "keys", "objects"} {
		id, ok := dirs[dir]
		if !ok {
			continue
		}
		list, err := c.list(ctx, "'"+id+"' in parents")
		if err != nil {
			return nil, nil, err
		}
		for _, f := range list {
			switch {
			case f.MimeType != folderType:
				path := strings.TrimPrefix(dir+"/"+f.Name, "/")
				found[path] = append(found[path], f)
			case dir == "" && (f.Name == "keys" || f.Name == "objects"):
				dirs[f.Name] = f.ID
			}
		}
	}
	return found, dirs, nil
}

// fill deja en folder exactamente los archivos de list y devuelve cuántos no hubo que
// subir, porque ya estaban ahí o en la copia previous.
func (c *Client) fill(ctx context.Context, dir, folder string, list []vault.File, previous map[string][]remoteFile) (int, error) {
	remote, dirs, err := c.children(ctx, folder)
	if err != nil {
		return 0, err
	}
	for _, name := range []string{"keys", "objects"} {
		if dirs[name] == "" {
			if dirs[name], err = c.createFolder(ctx, name, folder, nil); err != nil {
				return 0, err
			}
		}
	}
	local := map[string]bool{}
	for _, f := range list {
		local[f.Path] = true
	}
	for path, copies := range remote {
		if local[path] {
			continue
		}
		for _, f := range copies {
			if err := c.trash(ctx, f.ID); err != nil {
				return 0, err
			}
		}
	}

	var mu sync.Mutex
	resumed := 0
	report := reporter(ctx)
	err = parallel(ctx, list, func(ctx context.Context, f vault.File) error {
		file, err := files.Open(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil {
			return fmt.Errorf("leer Vault: %w", err)
		}
		defer func() { _ = file.Close() }()
		sum, err := hash(ctx, file)
		if err != nil {
			return fmt.Errorf("leer Vault: %w", err)
		}
		ready := false
		for _, old := range remote[f.Path] {
			if !ready && old.Size == f.Size && old.SHA256 == sum {
				ready = true
				continue
			}
			if err := c.trash(ctx, old.ID); err != nil {
				return err
			}
		}
		sub, name := "", f.Path
		if before, after, ok := strings.Cut(f.Path, "/"); ok {
			sub, name = before, after
		}
		for _, old := range previous[f.Path] {
			if !ready && old.Size == f.Size && old.SHA256 == sum {
				ready = c.duplicate(ctx, old, name, dirs[sub])
			}
		}
		if ready {
			mu.Lock()
			resumed++
			mu.Unlock()
			report(f.Size)
			return nil
		}
		if err := c.upload(ctx, file, f.Size, sum, name, dirs[sub], report); err != nil {
			return fmt.Errorf("subir %s: %w", f.Path, err)
		}
		return nil
	})
	return resumed, err
}

// Download recupera una copia en dst, que no debe existir y solo aparece si todo se
// descargó bien. No demuestra que el Vault se pueda abrir: para eso hay que
// verificarlo con una credencial.
func (c *Client) Download(ctx context.Context, v Vault, dst string) error {
	return files.WriteDir(ctx, dst, func(tmp string) error {
		found, _, err := c.children(ctx, v.id)
		if err != nil {
			return err
		}
		type item struct {
			path   string
			remote remoteFile
		}
		var list []item
		for path, copies := range found {
			if !vault.IsFormatFile(path) {
				continue // Ajeno al Vault; además evita rutas inesperadas.
			}
			for _, f := range copies[1:] {
				if f.SHA256 != copies[0].SHA256 {
					return fmt.Errorf("%s está repetido en la nube: %w", path, domain.ErrCorrupted)
				}
			}
			list = append(list, item{path, copies[0]})
		}
		if len(list) != v.Files {
			return fmt.Errorf("la copia en la nube está incompleta (%d de %d archivos): %w", len(list), v.Files, domain.ErrCorrupted)
		}
		for _, name := range []string{"keys", "objects"} {
			if err := os.Mkdir(filepath.Join(tmp, name), 0o700); err != nil {
				return fmt.Errorf("crear Vault: %w", err)
			}
		}
		report := reporter(ctx)
		if err := parallel(ctx, list, func(ctx context.Context, i item) error {
			if err := c.downloadFile(ctx, i.remote, filepath.Join(tmp, filepath.FromSlash(i.path)), report); err != nil {
				return fmt.Errorf("descargar %s: %w", i.path, err)
			}
			return nil
		}); err != nil {
			return err
		}
		if _, err := vault.Mode(tmp); err != nil {
			return fmt.Errorf("la copia en la nube no es un Vault completo: %w", domain.ErrCorrupted)
		}
		return nil
	})
}

func (c *Client) downloadFile(ctx context.Context, remote remoteFile, path string, report func(int64)) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := c.download(ctx, remote, f, report); err != nil {
		return err
	}
	sum, err := hash(ctx, io.NewSectionReader(f, 0, remote.Size))
	if err != nil {
		return err
	}
	if sum != remote.SHA256 {
		return fmt.Errorf("no coincide con la suma de comprobación: %w", domain.ErrCorrupted)
	}
	return f.Sync()
}

func hash(ctx context.Context, r io.Reader) (string, error) {
	h := sha256.New()
	// Sin avisar del avance: solo cuenta lo que se transfiere.
	_, err := io.Copy(h, files.ContextReader(files.WithProgress(ctx, nil), r))
	return hex.EncodeToString(h.Sum(nil)), err
}

// reporter permite que varias transferencias informen a la vez del avance de ctx.
func reporter(ctx context.Context) func(int64) {
	report := files.Progress(ctx)
	var mu sync.Mutex
	return func(n int64) {
		if report == nil || n == 0 {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		report(int(n))
	}
}

// parallel aplica fn a cada elemento con varios trabajadores. Se detiene con el
// primer error y espera a que terminen todos.
func parallel[T any](ctx context.Context, items []T, fn func(context.Context, T) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	queue := make(chan T)
	var wg sync.WaitGroup
	for range min(workers, len(items)) {
		wg.Go(func() {
			for item := range queue {
				if ctx.Err() == nil {
					if err := fn(ctx, item); err != nil {
						cancel(err)
					}
				}
			}
		})
	}
	for _, item := range items {
		queue <- item
	}
	close(queue)
	wg.Wait()
	return context.Cause(ctx)
}
