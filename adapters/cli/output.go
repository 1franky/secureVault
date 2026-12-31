package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/files"
)

// usageError indica un error en la forma de invocar el comando.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// exitCodes asocia cada error con su código de salida y su identificador JSON.
// Forman parte de la interfaz pública: están documentados en docs/cli.md.
var exitCodes = []struct {
	err  error
	exit int
	code string
}{
	{context.Canceled, 130, "canceled"},
	{domain.ErrEmptyPassword, 2, "empty_password"},
	{domain.ErrWeakPassword, 2, "weak_password"},
	{domain.ErrInvalidMode, 2, "invalid_mode"},
	{domain.ErrInvalidCredential, 3, "invalid_credential"},
	{domain.ErrCredentialMismatch, 3, "credential_mismatch"},
	{domain.ErrKeyNotFound, 3, "key_not_found"},
	{domain.ErrCorrupted, 4, "corrupted"},
	{domain.ErrUnsupportedVersion, 4, "unsupported_version"},
	{domain.ErrDestinationExists, 5, "destination_exists"},
	{domain.ErrEntryExists, 5, "entry_exists"},
	{domain.ErrKeyExists, 5, "key_exists"},
	{domain.ErrVaultBusy, 6, "vault_busy"},
	{domain.ErrNotVault, 7, "not_vault"},
	{domain.ErrEntryNotFound, 7, "entry_not_found"},
	{fs.ErrNotExist, 7, "not_found"},
}

func classify(err error) (exit int, code string) {
	var usage usageError
	if errors.As(err, &usage) {
		return 2, "usage"
	}
	for _, c := range exitCodes {
		if errors.Is(err, c.err) {
			return c.exit, c.code
		}
	}
	return 1, "error"
}

// fail muestra el error y devuelve el código de salida.
func (a *app) fail(err error) int {
	if err == nil {
		return 0
	}
	exit, code := classify(err)
	if a.json {
		_ = json.NewEncoder(a.errOut).Encode(map[string]any{"error": map[string]any{"code": code, "message": err.Error()}})
		return exit
	}
	msg := err.Error()
	if errors.Is(err, context.Canceled) {
		msg = "operación cancelada"
	}
	_, _ = fmt.Fprintf(a.errOut, "error: %s\n", printable(msg))
	return exit
}

// print escribe el resultado: value si se pidió JSON o el texto en caso contrario.
func (a *app) print(value any, format string, args ...any) error {
	if a.json {
		return json.NewEncoder(a.out).Encode(value)
	}
	_, err := fmt.Fprintf(a.out, format, args...)
	return err
}

// note muestra un aviso que no forma parte del resultado.
func (a *app) note(format string, args ...any) {
	if !a.json {
		_, _ = fmt.Fprintf(a.errOut, format+"\n", args...)
	}
}

// printable evita que un nombre con caracteres de control altere la terminal.
func printable(s string) string {
	for _, r := range s {
		if !strconv.IsPrint(r) {
			return strconv.Quote(s)
		}
	}
	return s
}

func size(n int64) string {
	if n < 1<<10 {
		return fmt.Sprintf("%d B", n)
	}
	value, unit := float64(n)/(1<<10), 0
	for value >= 1024 && unit < 3 {
		value /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", value, []string{"KiB", "MiB", "GiB", "TiB"}[unit])
}

// progress muestra el avance en la terminal; total es 0 si no se conoce. Hay que
// llamar a done al terminar.
func (a *app) progress(ctx context.Context, total int64) (_ context.Context, done func()) {
	if !a.showBar || a.json {
		return ctx, func() {}
	}
	const interval = 200 * time.Millisecond
	var read int64
	start := time.Now()
	last, width := start, 0
	show := func(line string) {
		_, _ = fmt.Fprintf(a.errOut, "\r%s%s", line, strings.Repeat(" ", max(0, width-len(line))))
		width = len(line)
	}
	report := func(n int) {
		read += int64(n)
		if time.Since(last) < interval {
			return
		}
		last = time.Now()
		speed := float64(read) / time.Since(start).Seconds()
		line := fmt.Sprintf("%s, %s/s", size(read), size(int64(speed)))
		if total > 0 {
			line = fmt.Sprintf("%d%% de %s, %s/s", min(100, read*100/total), size(total), size(int64(speed)))
		}
		show(line)
	}
	return files.WithProgress(ctx, report), func() {
		if width > 0 {
			show("")
			_, _ = fmt.Fprint(a.errOut, "\r")
		}
	}
}
