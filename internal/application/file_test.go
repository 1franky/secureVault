package application

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
)

func TestMain(m *testing.M) {
	crypto.UseFastPasswordsInTests()
	os.Exit(m.Run())
}

type paths struct{ dir, src, enc, dec string }

func newPaths(t *testing.T, content []byte) paths {
	t.Helper()
	dir := t.TempDir()
	p := paths{dir, filepath.Join(dir, "foto.jpg"), filepath.Join(dir, "foto.jpg.sv"), filepath.Join(dir, "salida.jpg")}
	if err := os.WriteFile(p.src, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func newIdentity(t *testing.T) *crypto.Identity {
	t.Helper()
	id, err := crypto.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(b)
	return b
}

func assertEqual(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s no coincide byte por byte", filepath.Base(path))
	}
}

func assertMissing(t *testing.T, p paths, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s no debería existir (error = %v)", filepath.Base(path), err)
	}
	if left, _ := filepath.Glob(filepath.Join(p.dir, ".securevault-*")); len(left) != 0 {
		t.Fatalf("quedaron temporales: %v", left)
	}
}

func TestFileRoundTrip(t *testing.T) {
	id := newIdentity(t)
	const password = "contraseña de prueba, no usar"
	contents := map[string][]byte{
		"vacío":   {},
		"binario": randomBytes(300_000),
		"texto":   []byte("línea 1\r\nlínea 2\n\x00fin"),
	}
	for name, content := range contents {
		t.Run("identidad/"+name, func(t *testing.T) {
			p := newPaths(t, content)
			if err := EncryptFile(t.Context(), EncryptFileRequest{Source: p.src, Destination: p.enc, Recipient: id.Recipient()}); err != nil {
				t.Fatal(err)
			}
			if err := DecryptFile(t.Context(), DecryptFileRequest{Source: p.enc, Destination: p.dec, Identity: id}); err != nil {
				t.Fatal(err)
			}
			assertEqual(t, p.dec, content)
			assertEqual(t, p.src, content)
		})
	}
	t.Run("contraseña", func(t *testing.T) {
		content := contents["binario"]
		p := newPaths(t, content)
		if err := EncryptFile(t.Context(), EncryptFileRequest{Source: p.src, Destination: p.enc, Password: password}); err != nil {
			t.Fatal(err)
		}
		if err := DecryptFile(t.Context(), DecryptFileRequest{Source: p.enc, Destination: p.dec, Password: password}); err != nil {
			t.Fatal(err)
		}
		assertEqual(t, p.dec, content)
		assertEqual(t, p.src, content)
	})
}

func TestDecryptFileFailurePublishesNothing(t *testing.T) {
	id := newIdentity(t)
	p := newPaths(t, randomBytes(300_000))
	if err := EncryptFile(t.Context(), EncryptFileRequest{Source: p.src, Destination: p.enc, Recipient: id.Recipient()}); err != nil {
		t.Fatal(err)
	}

	err := DecryptFile(t.Context(), DecryptFileRequest{Source: p.enc, Destination: p.dec, Identity: newIdentity(t)})
	if !errors.Is(err, domain.ErrInvalidCredential) {
		t.Fatalf("otra identidad: error = %v", err)
	}
	assertMissing(t, p, p.dec)

	// El daño está al final: antes de detectarlo ya se descifraron datos.
	info, err := os.Stat(p.enc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p.enc, info.Size()-1); err != nil {
		t.Fatal(err)
	}
	err = DecryptFile(t.Context(), DecryptFileRequest{Source: p.enc, Destination: p.dec, Identity: id})
	if !errors.Is(err, domain.ErrCorrupted) {
		t.Fatalf("archivo truncado: error = %v", err)
	}
	assertMissing(t, p, p.dec)
}

func TestFileCanceled(t *testing.T) {
	id := newIdentity(t)
	p := newPaths(t, []byte("contenido"))
	if err := EncryptFile(t.Context(), EncryptFileRequest{Source: p.src, Destination: p.enc, Recipient: id.Recipient()}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	other := p.enc + "2"
	if err := EncryptFile(ctx, EncryptFileRequest{Source: p.src, Destination: other, Recipient: id.Recipient()}); !errors.Is(err, context.Canceled) {
		t.Errorf("cifrar: error = %v", err)
	}
	assertMissing(t, p, other)
	if err := DecryptFile(ctx, DecryptFileRequest{Source: p.enc, Destination: p.dec, Identity: id}); !errors.Is(err, context.Canceled) {
		t.Errorf("descifrar: error = %v", err)
	}
	assertMissing(t, p, p.dec)
}

func TestFileCredentials(t *testing.T) {
	id := newIdentity(t)
	p := newPaths(t, []byte("contenido"))
	for name, err := range map[string]error{
		"cifrar sin credenciales":    EncryptFile(t.Context(), EncryptFileRequest{Source: p.src, Destination: p.enc}),
		"cifrar con ambas":           EncryptFile(t.Context(), EncryptFileRequest{Source: p.src, Destination: p.enc, Recipient: id.Recipient(), Password: "x"}),
		"descifrar sin credenciales": DecryptFile(t.Context(), DecryptFileRequest{Source: p.src, Destination: p.dec}),
		"descifrar con ambas":        DecryptFile(t.Context(), DecryptFileRequest{Source: p.src, Destination: p.dec, Identity: id, Password: "x"}),
	} {
		if !errors.Is(err, domain.ErrCredentialMismatch) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	assertMissing(t, p, p.enc)
	assertMissing(t, p, p.dec)
}

// La memoria reservada no debe crecer con el tamaño del archivo.
func TestLargeFileIsStreamed(t *testing.T) {
	const size, limit = 64 << 20, 8 << 20
	id := newIdentity(t)
	p := newPaths(t, nil)
	if err := os.Truncate(p.src, size); err != nil {
		t.Fatal(err)
	}

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := EncryptFile(t.Context(), EncryptFileRequest{Source: p.src, Destination: p.enc, Recipient: id.Recipient()}); err != nil {
		t.Fatal(err)
	}
	if err := DecryptFile(t.Context(), DecryptFileRequest{Source: p.enc, Destination: p.dec, Identity: id}); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)

	if used := after.TotalAlloc - before.TotalAlloc; used > limit {
		t.Fatalf("se reservaron %d MiB para un archivo de %d MiB", used>>20, size>>20)
	}
	info, err := os.Stat(p.dec)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != size {
		t.Fatalf("tamaño = %d, se esperaba %d", info.Size(), size)
	}
}
