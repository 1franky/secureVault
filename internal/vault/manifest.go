package vault

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"time"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

const (
	formatVersion = 1
	// maxManifestSize evita que un Vault ajeno agote la memoria al abrirlo.
	maxManifestSize = 256 << 20

	typeDir  = "dir"
	typeFile = "file"
)

type manifest struct {
	Version int     `json:"version"`
	VaultID string  `json:"vault_id"`
	Entries []Entry `json:"entries"`
}

// Entry describe un archivo o directorio guardado en el Vault.
type Entry struct {
	// Path es relativa y usa "/" en todos los sistemas.
	Path     string    `json:"path"`
	Type     string    `json:"type"`
	Modified time.Time `json:"modified"`

	// Los campos siguientes solo se usan en archivos. SHA256 es del contenido
	// original: une cada ruta con su objeto y detecta objetos intercambiados.
	Object     string `json:"object,omitempty"`
	Size       int64  `json:"size,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	Executable bool   `json:"executable,omitempty"`
}

// IsDir indica si la entrada es un directorio.
func (e Entry) IsDir() bool { return e.Type == typeDir }

// validate comprueba todo lo que el resto del paquete da por cierto. El
// contenido es auténtico, pero pudo crearlo otra persona.
func (m *manifest) validate() error {
	if !isHex(m.VaultID, 16) {
		return errors.New("identificador de Vault no válido")
	}
	dirs := map[string]bool{".": true}
	paths, objects := map[string]bool{}, map[string]bool{}
	for _, e := range m.Entries {
		if !fs.ValidPath(e.Path) || e.Path == "." {
			return fmt.Errorf("%q: %w", e.Path, domain.ErrUnsafePath)
		}
		if paths[e.Path] {
			return fmt.Errorf("ruta repetida: %q", e.Path)
		}
		paths[e.Path] = true
		if !dirs[path.Dir(e.Path)] {
			return fmt.Errorf("%q no está dentro de un directorio del Vault", e.Path)
		}
		switch e.Type {
		case typeDir:
			dirs[e.Path] = true
		case typeFile:
			if !isHex(e.Object, 16) || !isHex(e.SHA256, 32) || e.Size < 0 || objects[e.Object] {
				return fmt.Errorf("datos de archivo no válidos: %q", e.Path)
			}
			objects[e.Object] = true
		default:
			return fmt.Errorf("tipo desconocido en %q", e.Path)
		}
	}
	return nil
}

func readManifest(dir string, key *crypto.Identity) (*manifest, error) {
	m, _, err := readManifestSum(dir, key)
	return m, err
}

// readManifestSum devuelve también la suma SHA-256 del archivo cifrado.
func readManifestSum(dir string, key *crypto.Identity) (*manifest, string, error) {
	f, err := files.Open(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, "", fmt.Errorf("abrir manifiesto: %w", err)
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	buf := &limitedBuffer{max: maxManifestSize}
	if err := crypto.DecryptWithIdentity(buf, io.TeeReader(f, h), key); err != nil {
		if errors.Is(err, domain.ErrInvalidCredential) {
			// La clave salió de este mismo Vault: lo que no encaja es el manifiesto.
			err = domain.ErrCorrupted
		}
		return nil, "", fmt.Errorf("leer manifiesto: %w", err)
	}
	if _, err := io.Copy(h, f); err != nil {
		return nil, "", fmt.Errorf("leer manifiesto: %w", err)
	}
	m, err := parseManifest(buf.Bytes())
	return m, hex.EncodeToString(h.Sum(nil)), err
}

// parseManifest interpreta un manifiesto ya descifrado.
func parseManifest(data []byte) (*manifest, error) {
	// La versión se comprueba antes de interpretar el resto.
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return nil, fmt.Errorf("manifiesto: %w: %w", domain.ErrCorrupted, err)
	}
	if header.Version != formatVersion {
		return nil, fmt.Errorf("manifiesto versión %d: %w", header.Version, domain.ErrUnsupportedVersion)
	}
	var m manifest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // Al reescribir el manifiesto se perderían.
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("manifiesto: %w: %w", domain.ErrCorrupted, err)
	}
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("manifiesto: %w: %w", domain.ErrCorrupted, err)
	}
	return &m, nil
}

func writeManifest(ctx context.Context, dir string, key *crypto.Identity, m *manifest, overwrite bool) error {
	data, err := encodeManifest(m)
	if err != nil {
		return err
	}
	return files.Write(ctx, filepath.Join(dir, manifestName), overwrite, func(w io.Writer) error {
		return crypto.EncryptToRecipient(w, bytes.NewReader(data), key.Recipient())
	})
}

func encodeManifest(m *manifest) ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("manifiesto: %w", err)
	}
	data, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("manifiesto: %w", err)
	}
	if len(data) > maxManifestSize {
		return nil, errors.New("el Vault contiene demasiados elementos")
	}
	return data, nil
}

type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		return 0, errors.New("el manifiesto es demasiado grande")
	}
	return b.Buffer.Write(p)
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // Nunca devuelve error.
	return hex.EncodeToString(b)
}

func isHex(s string, size int) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == size && hex.EncodeToString(b) == s
}
