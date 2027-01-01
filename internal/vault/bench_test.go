package vault

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
)

// BenchmarkVault mide añadir, verificar y restaurar carpetas con la misma
// confirmación en disco que el uso real. Con -cpu se compara el número de
// archivos simultáneos.
func BenchmarkVault(b *testing.B) {
	for _, c := range []struct {
		name        string
		files, size int
	}{
		{"pequeños", 300, 10 << 10},
		{"medianos", 16, 16 << 20},
		{"grande", 1, 256 << 20},
	} {
		b.Run(c.name, func(b *testing.B) {
			src := filepath.Join(b.TempDir(), "datos")
			if err := os.Mkdir(src, 0o700); err != nil {
				b.Fatal(err)
			}
			data := make([]byte, c.size)
			_, _ = rand.NewChaCha8([32]byte{1}).Read(data)
			for i := range c.files {
				if err := os.WriteFile(filepath.Join(src, fmt.Sprint(i)), data, 0o600); err != nil {
					b.Fatal(err)
				}
			}
			id, err := crypto.GenerateIdentity()
			if err != nil {
				b.Fatal(err)
			}
			create := func(b *testing.B) *Vault {
				v, err := Create(b.Context(), filepath.Join(b.TempDir(), "v.svault"), domain.ModeIdentity, id.Recipient(), "")
				if err != nil {
					b.Fatal(err)
				}
				return v
			}
			total := int64(c.files * c.size)

			b.Run("añadir", func(b *testing.B) {
				b.SetBytes(total)
				for b.Loop() {
					b.StopTimer()
					v := create(b)
					b.StartTimer()
					if _, err := v.Add(b.Context(), src, false); err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					_ = os.RemoveAll(v.dir)
					b.StartTimer()
				}
			})

			v := create(b)
			if _, err := v.Add(b.Context(), src, false); err != nil {
				b.Fatal(err)
			}
			b.Run("verificar", func(b *testing.B) {
				b.SetBytes(total)
				for b.Loop() {
					if r, err := v.Verify(b.Context()); err != nil || r.Files != c.files {
						b.Fatalf("informe = %+v, error = %v", r, err)
					}
				}
			})
			b.Run("restaurar", func(b *testing.B) {
				b.SetBytes(total)
				dst := filepath.Join(b.TempDir(), "salida")
				for b.Loop() {
					if err := v.Restore(b.Context(), dst); err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					_ = os.RemoveAll(dst)
					b.StartTimer()
				}
			})
		})
	}
}
