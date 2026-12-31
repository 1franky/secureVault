// Command pack empaqueta un directorio en un .tar.gz o .zip que solo depende de su
// contenido: orden, fechas, permisos y propietarios son siempre los mismos.
//
//	pack DESTINO DIRECTORIO
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 3 {
		log.Fatal("uso: pack DESTINO DIRECTORIO")
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		log.Fatal(err)
	}
}

func run(dst, dir string) (err error) {
	seconds, err := strconv.ParseInt(os.Getenv("SOURCE_DATE_EPOCH"), 10, 64)
	if err != nil {
		return fmt.Errorf("SOURCE_DATE_EPOCH: %w", err)
	}
	date := time.Unix(seconds, 0).UTC()
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()

	if strings.HasSuffix(dst, ".zip") {
		z := zip.NewWriter(f)
		err := walk(dir, func(name string, mode fs.FileMode, size int64, r io.Reader) error {
			h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: date}
			h.SetMode(mode)
			w, err := z.CreateHeader(h)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, r)
			return err
		})
		return errors.Join(err, z.Close())
	}
	g := gzip.NewWriter(f)
	t := tar.NewWriter(g)
	err = walk(dir, func(name string, mode fs.FileMode, size int64, r io.Reader) error {
		if err := t.WriteHeader(&tar.Header{Name: name, Mode: int64(mode), Size: size, ModTime: date, Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := io.Copy(t, r)
		return err
	})
	return errors.Join(err, t.Close(), g.Close())
}

// walk recorre los archivos en orden alfabético. Los nombres empiezan por el de dir.
func walk(dir string, add func(name string, mode fs.FileMode, size int64, r io.Reader) error) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s no es un archivo regular", p)
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if info.Mode()&0o100 != 0 {
			mode = 0o755
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		return add(path.Join(filepath.Base(dir), filepath.ToSlash(rel)), mode, info.Size(), in)
	})
}
