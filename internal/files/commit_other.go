//go:build !darwin

package files

import "os"

// Fuera de macOS no hay una forma equivalente de confirmar varios archivos a la vez:
// cada uno queda confirmado al escribirlo.

func sendFile(f *os.File) error { return f.Sync() }

func sendDir(dir string) { syncDir(dir) }

func flush(string) error { return nil }
