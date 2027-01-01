package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/1franky/secureVault/internal/application"
	"github.com/1franky/secureVault/internal/files"
)

// usageError indica un error en la forma de invocar el comando.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// exitCodes asocia cada identificador de error con su código de salida; los que no
// figuran devuelven 1. Forman parte de la interfaz pública: véase docs/cli.md.
var exitCodes = map[string]int{
	"empty_password":      2,
	"weak_password":       2,
	"invalid_mode":        2,
	"invalid_credential":  3,
	"credential_mismatch": 3,
	"key_not_found":       3,
	"corrupted":           4,
	"unsupported_version": 4,
	"destination_exists":  5,
	"entry_exists":        5,
	"key_exists":          5,
	"vault_busy":          6,
	"not_vault":           7,
	"entry_not_found":     7,
	"not_found":           7,
	"cloud_client":        2,
	"cloud_login":         3,
	"cloud_not_found":     7,
	"cloud_full":          8,
	"cloud_unavailable":   8,
	"copy_conflict":       5,
	"copy_incomplete":     8,
	"sync_active":         5,
	"sync_folder":         8,
	"sync_restored":       5,
	"canceled":            130,
}

func classify(err error) (exit int, code string) {
	var usage usageError
	if errors.As(err, &usage) {
		return 2, "usage"
	}
	code = application.ErrorCode(err)
	if exit, ok := exitCodes[code]; ok {
		return exit, code
	}
	return 1, code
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
