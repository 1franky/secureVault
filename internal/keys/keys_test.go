package keys

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
)

func TestMain(m *testing.M) {
	keyring.MockInit() // Las pruebas nunca tocan el almacén real.
	crypto.UseFastPasswordsInTests()
	os.Exit(m.Run())
}

func newIdentity(t *testing.T) *crypto.Identity {
	t.Helper()
	id, err := crypto.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSaveAndGet(t *testing.T) {
	keyring.MockInit()
	first := newIdentity(t)
	if names, err := List(); err != nil || len(names) != 0 {
		t.Fatalf("lista inicial = %v, error = %v", names, err)
	}
	if err := Save("personal", first); err != nil {
		t.Fatal(err)
	}
	if err := Save("personal", newIdentity(t)); !errors.Is(err, domain.ErrKeyExists) {
		t.Fatalf("repetida: error = %v", err)
	}
	if got, err := Get("personal"); err != nil || got.Secret() != first.Secret() {
		t.Fatalf("la identidad guardada cambió, error = %v", err)
	}
	if _, err := Get("otra"); !errors.Is(err, domain.ErrKeyNotFound) {
		t.Fatalf("inexistente: error = %v", err)
	}
	for _, name := range []string{"", "a b", "../x", "-\n", "ñ"} {
		if err := Save(name, first); err == nil {
			t.Errorf("se aceptó el nombre %q", name)
		}
	}
	if names, err := List(); err != nil || !slices.Equal(names, []string{"personal"}) {
		t.Fatalf("lista = %v, error = %v", names, err)
	}
}

func TestKeyringUnavailable(t *testing.T) {
	want := errors.New("sin almacén")
	keyring.MockInitWithError(want)
	defer keyring.MockInit()
	_, errGet := Get("x")
	_, errList := List()
	for name, err := range map[string]error{"Get": errGet, "List": errList, "Save": Save("x", newIdentity(t))} {
		if !errors.Is(err, want) || errors.Is(err, domain.ErrKeyNotFound) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

func TestBackup(t *testing.T) {
	id := newIdentity(t)
	path := filepath.Join(t.TempDir(), "respaldo.age")
	if err := WriteBackup(t.Context(), path, id, "secreta"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("AGE-SECRET")) {
		t.Fatal("el respaldo contiene la clave sin cifrar")
	}
	if got, err := ReadBackup(path, "secreta"); err != nil || got.Secret() != id.Secret() {
		t.Fatalf("el respaldo no recupera la identidad, error = %v", err)
	}
	if _, err := ReadBackup(path, "otra"); !errors.Is(err, domain.ErrInvalidCredential) {
		t.Errorf("otra contraseña: error = %v", err)
	}
	if err := WriteBackup(t.Context(), path, id, "secreta"); !errors.Is(err, domain.ErrDestinationExists) {
		t.Errorf("respaldo existente: error = %v", err)
	}
}
