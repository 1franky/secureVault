// Package files lee y escribe archivos de forma segura: el resultado solo
// aparece en su destino cuando está completo.
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/1franky/secureVault/internal/domain"
)

// TempPattern identifica los temporales, que se crean junto al destino.
const TempPattern = ".securevault-*.tmp"

// Process aplica transform al contenido de src y publica el resultado en dst.
//
// Escribe en un temporal del mismo directorio y lo renombra solo si todo termina
// bien; ante un error o una cancelación, lo elimina y no toca dst. Nunca modifica
// src. Si dst existe, devuelve ErrDestinationExists salvo que overwrite sea true.
//
// El resultado se crea con permisos de lectura y escritura solo para el usuario.
func Process(ctx context.Context, src, dst string, overwrite bool, transform func(io.Writer, io.Reader) error) error {
	if err := process(ctx, src, dst, overwrite, transform, (*os.File).Sync); err != nil {
		return err
	}
	syncDir(filepath.Dir(dst))
	return nil
}

// ProcessDeferred es como Process, pero un corte de energía puede perder el resultado
// hasta que se llame a Commit. Sirve para crear muchos archivos sin esperar al disco
// con cada uno.
func ProcessDeferred(ctx context.Context, src, dst string, overwrite bool, transform func(io.Writer, io.Reader) error) error {
	return process(ctx, src, dst, overwrite, transform, sendFile)
}

// Commit confirma en el disco los archivos creados con ProcessDeferred. dirs son los
// directorios que los contienen y file, uno cualquiera de ellos; todos deben estar en
// el mismo dispositivo. Si falla, ninguno debe darse por guardado.
func Commit(dirs []string, file string) error {
	if skipSync {
		return nil
	}
	for _, dir := range dirs {
		sendDir(dir)
	}
	return flush(file)
}

func process(ctx context.Context, src, dst string, overwrite bool, transform func(io.Writer, io.Reader) error, sync func(*os.File) error) error {
	in, before, err := openSource(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	if info, err := os.Stat(dst); err == nil && os.SameFile(before, info) {
		return fmt.Errorf("%s: %w", dst, domain.ErrSameFile)
	}
	return writeSynced(ctx, dst, overwrite, func(w io.Writer) error {
		counted := &countingReader{r: in}
		if err := transform(w, ContextReader(ctx, counted)); err != nil {
			return err
		}
		after, err := in.Stat()
		if err != nil {
			return fmt.Errorf("comprobar origen: %w", err)
		}
		if counted.n != before.Size() || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
			return fmt.Errorf("%s: %w", src, domain.ErrSourceChanged)
		}
		return nil
	}, sync)
}

// Write publica en dst lo que escriba write, con las mismas garantías que Process.
func Write(ctx context.Context, dst string, overwrite bool, write func(io.Writer) error) error {
	if err := writeSynced(ctx, dst, overwrite, write, (*os.File).Sync); err != nil {
		return err
	}
	syncDir(filepath.Dir(dst))
	return nil
}

func writeSynced(ctx context.Context, dst string, overwrite bool, write func(io.Writer) error, sync func(*os.File) error) error {
	if err := checkDestination(dst, overwrite); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), TempPattern)
	if err != nil {
		return fmt.Errorf("crear temporal: %w", err)
	}
	defer func() {
		// Tras publicar ya no existe, o es un segundo enlace que sobra. En
		// Windows hay que cerrarlo antes de eliminarlo.
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	if err := write(tmp); err != nil {
		return err
	}
	if !skipSync {
		if err := sync(tmp); err != nil {
			return fmt.Errorf("sincronizar temporal: %w", err)
		}
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("cerrar temporal: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return publish(tmp.Name(), dst, overwrite)
}

func openSource(path string) (*os.File, fs.FileInfo, error) {
	// Se comprueba antes de abrir porque abrir una tubería puede bloquearse.
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("abrir origen: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s: %w", path, domain.ErrNotRegularFile)
	}
	f, err := Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("abrir origen: %w", err)
	}
	if info, err = f.Stat(); err != nil {
		_ = f.Close()
		return nil, nil, fmt.Errorf("abrir origen: %w", err)
	}
	return f, info, nil
}

// openAttempts limita las veces que se abre un archivo cuyo contenido no aparece.
const openAttempts = 20

// readFirst es variable solo para las pruebas.
var readFirst = func(f *os.File) (int, error) { return f.ReadAt(make([]byte, 1), 0) }

// Open abre un archivo regular para leerlo cuando su contenido ya está disponible.
//
// En carpetas sincronizadas, el archivo puede estar solo en la nube. macOS lo descarga
// al leerlo, pero esa primera lectura puede indicar el fin del archivo sin entregar
// nada; hay que volver a abrirlo para obtener el contenido.
func Open(path string) (*os.File, error) {
	for attempt := 1; ; attempt++ {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		info, err := f.Stat()
		if err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			_, err = readFirst(f)
		}
		if err == nil {
			return f, nil
		}
		_ = f.Close()
		if !errors.Is(err, io.EOF) {
			return nil, err
		}
		if attempt == openAttempts {
			return nil, fmt.Errorf("%s: el contenido no está disponible en este equipo: %w", path, io.ErrUnexpectedEOF)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// checkDestination descarta pronto los destinos no válidos, antes de procesar un
// archivo grande. La garantía de no sobrescribir la da publish.
func checkDestination(dst string, overwrite bool) error {
	info, err := os.Lstat(dst)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("comprobar destino: %w", err)
	case !overwrite:
		return fmt.Errorf("%s: %w", dst, domain.ErrDestinationExists)
	case !info.Mode().IsRegular():
		return fmt.Errorf("%s: %w", dst, domain.ErrNotRegularFile)
	}
	return nil
}

// WriteDir publica en dst un directorio completo: build lo prepara en un
// temporal y solo recibe su nombre definitivo si no hay errores. dst no debe
// existir.
func WriteDir(ctx context.Context, dst string, build func(dir string) error) error {
	if err := checkDestination(dst, false); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dst), TempPattern)
	if err != nil {
		return fmt.Errorf("crear temporal: %w", err)
	}
	// Tras publicar ya no existe y RemoveAll no hace nada.
	defer func() { _ = os.RemoveAll(tmp) }()

	if err := build(tmp); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkDestination(dst, false); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("publicar directorio: %w", err)
	}
	syncDir(filepath.Dir(dst))
	return nil
}

func publish(tmp, dst string, overwrite bool) error {
	if overwrite {
		if err := os.Rename(tmp, dst); err != nil {
			return fmt.Errorf("publicar resultado: %w", err)
		}
		return nil
	}
	// os.Rename reemplaza el destino; un enlace falla si ya existe, incluso si
	// otro proceso lo creó hace un instante.
	err := os.Link(tmp, dst)
	if err == nil {
		return nil
	}
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s: %w", dst, domain.ErrDestinationExists)
	}
	return publishReserved(tmp, dst)
}

// publishReserved sirve para sistemas de archivos sin enlaces, como exFAT:
// reserva el nombre con un archivo vacío y lo reemplaza. Un corte entre ambos
// pasos puede dejar ese archivo vacío.
func publishReserved(tmp, dst string) error {
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s: %w", dst, domain.ErrDestinationExists)
	}
	if err != nil {
		return fmt.Errorf("reservar destino: %w", err)
	}
	err = f.Close()
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("publicar resultado: %w", err)
	}
	return nil
}

var skipSync bool

// SkipSyncInTests evita esperar al disco en las pruebas que escriben miles de archivos.
// Falla si no se está ejecutando una prueba.
func SkipSyncInTests() {
	if !testing.Testing() {
		panic("SkipSyncInTests solo puede usarse en pruebas")
	}
	skipSync = true
}

// syncDir intenta que los nombres creados en dir resistan un corte de energía. No
// todos los sistemas lo permiten y el resultado ya es visible, así que no falla.
func syncDir(dir string) {
	if runtime.GOOS == "windows" || skipSync {
		return
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

type progressKey struct{}

// WithProgress hace que las lecturas realizadas con ctx avisen a report de los
// bytes leídos.
func WithProgress(ctx context.Context, report func(n int)) context.Context {
	return context.WithValue(ctx, progressKey{}, report)
}

// Progress devuelve la función indicada en WithProgress, o nil.
func Progress(ctx context.Context) func(n int) {
	report, _ := ctx.Value(progressKey{}).(func(int))
	return report
}

// ContextReader devuelve un lector que falla cuando se cancela ctx.
func ContextReader(ctx context.Context, r io.Reader) io.Reader {
	return &contextReader{ctx, r, Progress(ctx)}
}

type contextReader struct {
	ctx    context.Context
	r      io.Reader
	report func(int) // Puede ser nil.
}

func (c *contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	if c.report != nil {
		c.report(n)
	}
	return n, err
}
