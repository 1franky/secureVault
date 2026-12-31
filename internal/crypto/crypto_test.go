package crypto

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	"github.com/1franky/secureVault/internal/domain"
)

const (
	testPassword = "contraseña de prueba, no usar"
	chunk        = 64 * 1024 // Tamaño de bloque de age.
)

func TestMain(m *testing.M) {
	UseFastPasswordsInTests()
	os.Exit(m.Run())
}

func newIdentity(t *testing.T) *Identity {
	t.Helper()
	i, err := GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func testData(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(b)
	return b
}

// method reúne las dos formas de cifrar para probarlas por igual.
type method struct {
	name         string
	encrypt      func(io.Writer, io.Reader) error
	decrypt      func(io.Writer, io.Reader) error
	decryptWrong func(io.Writer, io.Reader) error
}

func methods(t *testing.T) []method {
	id, other := newIdentity(t), newIdentity(t)
	return []method{
		{
			"identidad",
			func(w io.Writer, r io.Reader) error { return EncryptToRecipient(w, r, id.Recipient()) },
			func(w io.Writer, r io.Reader) error { return DecryptWithIdentity(w, r, id) },
			func(w io.Writer, r io.Reader) error { return DecryptWithIdentity(w, r, other) },
		},
		{
			"contraseña",
			func(w io.Writer, r io.Reader) error { return EncryptWithPassword(w, r, testPassword) },
			func(w io.Writer, r io.Reader) error { return DecryptWithPassword(w, r, testPassword) },
			func(w io.Writer, r io.Reader) error { return DecryptWithPassword(w, r, "otra") },
		},
	}
}

func TestRoundTrip(t *testing.T) {
	for _, m := range methods(t) {
		for _, size := range []int{0, 1, chunk - 1, chunk, chunk + 1, 3*chunk + 7} {
			t.Run(fmt.Sprintf("%s/%d", m.name, size), func(t *testing.T) {
				want := testData(size)
				var enc, dec bytes.Buffer
				if err := m.encrypt(&enc, bytes.NewReader(want)); err != nil {
					t.Fatal(err)
				}
				if size > 16 && bytes.Contains(enc.Bytes(), want[:16]) {
					t.Fatal("el resultado contiene datos sin cifrar")
				}
				if err := m.decrypt(&dec, &enc); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(dec.Bytes(), want) {
					t.Fatal("los datos recuperados no coinciden")
				}
			})
		}
	}
}

func TestDecryptWrongCredential(t *testing.T) {
	for _, m := range methods(t) {
		t.Run(m.name, func(t *testing.T) {
			var enc, dec bytes.Buffer
			if err := m.encrypt(&enc, strings.NewReader("secreto")); err != nil {
				t.Fatal(err)
			}
			if err := m.decryptWrong(&dec, &enc); !errors.Is(err, domain.ErrInvalidCredential) {
				t.Fatalf("error = %v, se esperaba ErrInvalidCredential", err)
			}
			if dec.Len() != 0 {
				t.Fatal("se escribieron datos con una credencial incorrecta")
			}
		})
	}
}

func TestDecryptCorrupted(t *testing.T) {
	flip := func(pos func(int) int) func([]byte) []byte {
		return func(b []byte) []byte { b[pos(len(b))] ^= 1; return b }
	}
	const sealed = chunk + 16 // Bloque más etiqueta de autenticación.
	tests := []struct {
		name   string
		damage func([]byte) []byte
	}{
		{"primer byte", flip(func(int) int { return 0 })},
		{"primer bloque", flip(func(n int) int { return n - 2*sealed + 5 })},
		{"último byte", flip(func(n int) int { return n - 1 })},
		{"truncado dentro de un bloque", func(b []byte) []byte { return b[:len(b)-1] }},
		{"truncado en límite de bloque", func(b []byte) []byte { return b[:len(b)-sealed] }},
		{"datos añadidos", func(b []byte) []byte { return append(b, 'x') }},
		{"vacío", func([]byte) []byte { return nil }},
		{"otro formato", func([]byte) []byte { return []byte("no es un archivo age") }},
	}
	for _, m := range methods(t) {
		var enc bytes.Buffer
		if err := m.encrypt(&enc, bytes.NewReader(testData(2*chunk))); err != nil {
			t.Fatal(err)
		}
		for _, tt := range tests {
			t.Run(m.name+"/"+tt.name, func(t *testing.T) {
				damaged := tt.damage(bytes.Clone(enc.Bytes()))
				err := m.decrypt(io.Discard, bytes.NewReader(damaged))
				if !errors.Is(err, domain.ErrCorrupted) {
					t.Fatalf("error = %v, se esperaba ErrCorrupted", err)
				}
			})
		}
	}
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error)  { return 0, f.err }
func (f failing) Write([]byte) (int, error) { return 0, f.err }

func TestIOErrors(t *testing.T) {
	errIO := errors.New("fallo de disco")
	bad := failing{errIO}
	for _, m := range methods(t) {
		var enc bytes.Buffer
		if err := m.encrypt(&enc, bytes.NewReader(testData(2*chunk))); err != nil {
			t.Fatal(err)
		}
		half := func() io.Reader {
			return io.MultiReader(bytes.NewReader(enc.Bytes()[:enc.Len()/2]), bad)
		}
		tests := map[string]error{
			"cifrar/lectura":      m.encrypt(io.Discard, bad),
			"cifrar/escritura":    m.encrypt(bad, strings.NewReader("x")),
			"descifrar/cabecera":  m.decrypt(io.Discard, bad),
			"descifrar/lectura":   m.decrypt(io.Discard, half()),
			"descifrar/escritura": m.decrypt(bad, bytes.NewReader(enc.Bytes())),
		}
		for name, err := range tests {
			if !errors.Is(err, errIO) || errors.Is(err, domain.ErrCorrupted) {
				t.Errorf("%s/%s: error = %v, se esperaba solo el fallo de E/S", m.name, name, err)
			}
		}
	}
}

func TestEmptyPassword(t *testing.T) {
	if err := EncryptWithPassword(io.Discard, strings.NewReader("x"), ""); !errors.Is(err, domain.ErrEmptyPassword) {
		t.Errorf("cifrar: error = %v", err)
	}
	if err := DecryptWithPassword(io.Discard, strings.NewReader("x"), ""); !errors.Is(err, domain.ErrEmptyPassword) {
		t.Errorf("descifrar: error = %v", err)
	}
}

func TestWorkFactor(t *testing.T) {
	// Un archivo que exige demasiada memoria se rechaza antes de derivar la clave.
	var enc bytes.Buffer
	if err := EncryptWithPassword(&enc, strings.NewReader("x"), testPassword); err != nil {
		t.Fatal(err)
	}
	costly := bytes.Replace(enc.Bytes(), []byte(" 10\n"), fmt.Appendf(nil, " %d\n", maxWorkFactor+1), 1)
	if bytes.Equal(costly, enc.Bytes()) {
		t.Fatal("no se encontró el factor de trabajo en la cabecera")
	}
	err := DecryptWithPassword(io.Discard, bytes.NewReader(costly), testPassword)
	if !errors.Is(err, domain.ErrCorrupted) {
		t.Fatalf("error = %v, se esperaba ErrCorrupted", err)
	}
}

func TestProductionWorkFactor(t *testing.T) {
	workFactor = defaultWorkFactor
	defer func() { workFactor = 10 }()

	var enc, dec bytes.Buffer
	if err := EncryptWithPassword(&enc, strings.NewReader("hola"), testPassword); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(enc.Bytes(), []byte(" 18\n")) {
		t.Fatal("la cabecera no usa el factor de trabajo de producción")
	}
	if err := DecryptWithPassword(&dec, &enc, testPassword); err != nil || dec.String() != "hola" {
		t.Fatalf("resultado = %q, error = %v", dec.String(), err)
	}
}

func TestKeyEncoding(t *testing.T) {
	id := newIdentity(t)
	parsed, err := ParseIdentity(id.Secret())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Recipient().String() != id.Recipient().String() {
		t.Fatal("la identidad leída no corresponde a la original")
	}
	r, err := ParseRecipient(id.Recipient().String())
	if err != nil || r.String() != id.Recipient().String() {
		t.Fatalf("destinatario = %v, error = %v", r, err)
	}
}

func TestInvalidKeyDoesNotLeak(t *testing.T) {
	secret := newIdentity(t).Secret()
	_, errIdentity := ParseIdentity(secret + "x")
	_, errRecipient := ParseRecipient(secret)
	for _, err := range []error{errIdentity, errRecipient} {
		if !errors.Is(err, domain.ErrInvalidKey) {
			t.Fatalf("error = %v, se esperaba ErrInvalidKey", err)
		}
		if strings.Contains(strings.ToUpper(err.Error()), "AGE-SECRET") {
			t.Fatal("el error incluye la clave privada")
		}
	}
}

func TestIdentityIsRedacted(t *testing.T) {
	id := newIdentity(t)
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		for _, v := range []any{id, *id, struct{ Key *Identity }{id}} {
			if got := fmt.Sprintf(format, v); strings.Contains(got, id.Secret()) {
				t.Errorf("%s muestra la clave privada", format)
			}
		}
		if got := fmt.Sprintf(format, id); got != "[identidad privada]" {
			t.Errorf("%s = %q", format, got)
		}
	}
}

func TestIsPasswordProtected(t *testing.T) {
	for i, m := range methods(t) {
		var enc bytes.Buffer
		if err := m.encrypt(&enc, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
		if got, err := IsPasswordProtected(&enc); err != nil || got != (i == 1) {
			t.Errorf("%s: resultado = %v, error = %v", m.name, got, err)
		}
	}
	if _, err := IsPasswordProtected(strings.NewReader("otra cosa")); !errors.Is(err, domain.ErrCorrupted) {
		t.Errorf("error = %v, se esperaba ErrCorrupted", err)
	}
}
