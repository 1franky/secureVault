package application

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

// Extensiones de los datos cifrados.
const (
	FileExt  = ".sv"
	VaultExt = ".svault"
)

// NeedsVault indica si source solo se puede cifrar creando un Vault.
func NeedsVault(source fs.FileInfo, mode domain.Mode) bool {
	return source.IsDir() || mode == domain.ModeBoth
}

// EncryptOutput propone dónde guardar el resultado de cifrar source.
func EncryptOutput(source string, toVault bool) (string, error) {
	// Se resuelve la ruta para que "." o ".." tengan un nombre.
	abs, err := filepath.Abs(source)
	if err != nil {
		return "", fmt.Errorf("origen: %w", err)
	}
	if toVault {
		return abs + VaultExt, nil
	}
	return abs + FileExt, nil
}

// DecryptOutput propone dónde guardar el resultado de descifrar source. Devuelve
// false si el nombre no permite deducirlo.
func DecryptOutput(source string, isVault bool) (string, bool) {
	if isVault {
		return strings.TrimSuffix(filepath.Clean(source), VaultExt) + "-restaurado", true
	}
	output, ok := strings.CutSuffix(source, FileExt)
	return output, ok && filepath.Base(source) != FileExt
}

// FileMode indica con qué credencial se abre un archivo cifrado individual.
func FileMode(path string) (domain.Mode, error) {
	f, err := files.Open(path)
	if err != nil {
		return "", fmt.Errorf("abrir archivo: %w", err)
	}
	defer func() { _ = f.Close() }()
	byPassword, err := crypto.IsPasswordProtected(f)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if byPassword {
		return domain.ModePassword, nil
	}
	return domain.ModeIdentity, nil
}
