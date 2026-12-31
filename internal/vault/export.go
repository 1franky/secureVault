package vault

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// File es un archivo del formato de Vault. Path es relativa y usa "/".
type File struct {
	Path string
	Size int64
}

// IsFormatFile indica si path es uno de los archivos que forman un Vault. Sirve
// para no copiar archivos ajenos ni aceptar rutas inesperadas.
func IsFormatFile(path string) bool {
	switch path {
	case manifestName, "keys/" + identityKeyName, "keys/" + passwordKeyName:
		return true
	}
	name, ok := strings.CutPrefix(path, objectsDir+"/")
	id, isObject := strings.CutSuffix(name, objectExt)
	return ok && isObject && isHex(id, 16)
}

// Files devuelve los archivos necesarios para copiar el Vault de dir. No requiere
// abrirlo y omite los archivos ajenos.
func Files(dir string) ([]File, error) {
	if _, err := Mode(dir); err != nil {
		return nil, err
	}
	var list []File
	for _, sub := range []string{"", "keys", objectsDir} {
		found, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil {
			return nil, fmt.Errorf("listar Vault: %w", err)
		}
		for _, f := range found {
			path := f.Name()
			if sub != "" {
				path = sub + "/" + path
			}
			if !f.Type().IsRegular() || !IsFormatFile(path) {
				continue
			}
			info, err := f.Info()
			if errors.Is(err, fs.ErrNotExist) {
				continue // Se eliminó mientras se listaba.
			}
			if err != nil {
				return nil, fmt.Errorf("listar Vault: %w", err)
			}
			list = append(list, File{path, info.Size()})
		}
	}
	return list, nil
}

// Export llama a fn con los archivos del Vault de dir e impide que otra operación
// lo modifique mientras tanto.
func Export(dir string, fn func([]File) error) error {
	if !IsVault(dir) {
		_, err := Mode(dir)
		return err
	}
	unlock, err := lock(filepath.Join(dir, lockName))
	if err != nil {
		return err
	}
	defer unlock()
	list, err := Files(dir)
	if err != nil {
		return err
	}
	return fn(list)
}
