package files

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// sendFile entrega el contenido de f a la unidad sin esperar a que lo guarde. Esa
// espera es la parte lenta de File.Sync y la hace flush una sola vez.
func sendFile(f *os.File) error {
	for {
		if err := syscall.Fsync(int(f.Fd())); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// sendDir hace lo mismo con los nombres creados en dir. Como syncDir, no falla.
func sendDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = sendFile(d)
		_ = d.Close()
	}
}

// flush espera a que la unidad guarde todo lo que se le entregó. En macOS, File.Sync
// usa F_FULLFSYNC, que también cubre los demás archivos del mismo dispositivo
// enviados antes; véase fcntl(2).
func flush(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("confirmar en el disco: %w", err)
	}
	defer func() { _ = f.Close() }()
	if err := f.Sync(); err != nil {
		return fmt.Errorf("confirmar en el disco: %w", err)
	}
	return nil
}
