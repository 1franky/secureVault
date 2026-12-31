package crypto

import (
	"bytes"
	"errors"
	"testing"

	"github.com/1franky/secureVault/internal/domain"
)

// FuzzDecrypt altera un archivo cifrado: el resultado solo puede ser el original o
// un error clasificado.
func FuzzDecrypt(f *testing.F) {
	id, err := GenerateIdentity()
	if err != nil {
		f.Fatal(err)
	}
	want := bytes.Repeat([]byte("SecureVault "), 100)
	var encrypted bytes.Buffer
	if err := EncryptToRecipient(&encrypted, bytes.NewReader(want), id.Recipient()); err != nil {
		f.Fatal(err)
	}
	f.Add(0, byte(1))
	f.Add(encrypted.Len()-1, byte(0x80))
	f.Add(encrypted.Len()/2, byte(0xff))
	f.Fuzz(func(t *testing.T, position int, change byte) {
		data := bytes.Clone(encrypted.Bytes())
		data[uint(position)%uint(len(data))] ^= change
		var got bytes.Buffer
		err := DecryptWithIdentity(&got, bytes.NewReader(data), id)
		switch {
		case err == nil && !bytes.Equal(got.Bytes(), want):
			t.Fatal("se aceptó contenido alterado")
		case err != nil && !errors.Is(err, domain.ErrCorrupted) && !errors.Is(err, domain.ErrInvalidCredential):
			t.Fatalf("error sin clasificar: %v", err)
		}
	})
}

func BenchmarkEncrypt(b *testing.B) {
	id, err := GenerateIdentity()
	if err != nil {
		b.Fatal(err)
	}
	data := make([]byte, 64<<20)
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if err := EncryptToRecipient(discard{}, bytes.NewReader(data), id.Recipient()); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecrypt(b *testing.B) {
	id, err := GenerateIdentity()
	if err != nil {
		b.Fatal(err)
	}
	data := make([]byte, 64<<20)
	var encrypted bytes.Buffer
	if err := EncryptToRecipient(&encrypted, bytes.NewReader(data), id.Recipient()); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		if err := DecryptWithIdentity(discard{}, bytes.NewReader(encrypted.Bytes()), id); err != nil {
			b.Fatal(err)
		}
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
