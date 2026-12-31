package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/1franky/secureVault/internal/application"
	"github.com/1franky/secureVault/internal/autocopy"
)

func autoCopies() (*autocopy.Manager, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	// Es la misma carpeta que usa la aplicación de escritorio.
	return autocopy.New(filepath.Join(dir, "SecureVault")), nil
}

func destination(folder string) string {
	if folder == "" {
		return "Google Drive"
	}
	return printable(folder)
}

func (a *app) cloudAutoCommand() *cobra.Command {
	cmd := a.group("auto", "Mantiene copias al día automáticamente")
	cmd.AddCommand(a.autoEnableCommand(), a.autoDisableCommand(), a.autoListCommand(), a.autoRunCommand())
	return cmd
}

func (a *app) autoEnableCommand() *cobra.Command {
	var folder string
	cmd := a.command("enable VAULT", "Activa la copia automática de un Vault", 1, 1, func(_ context.Context, args []string) error {
		m, err := autoCopies()
		if err != nil {
			return err
		}
		k, err := autocopy.NewKey(args[0], folder)
		if err != nil {
			return err
		}
		if err := m.Enable(k); err != nil {
			return err
		}
		a.note("Se copia mientras la aplicación de escritorio está abierta, o con: securevault cloud auto run")
		return a.print(k, "Copia automática activada: %s en %s\n", printable(k.Vault), destination(k.Folder))
	})
	return folderFlag(cmd, &folder)
}

func (a *app) autoDisableCommand() *cobra.Command {
	var folder string
	cmd := a.command("disable VAULT", "Desactiva la copia automática y conserva lo ya copiado", 1, 1, func(_ context.Context, args []string) error {
		m, err := autoCopies()
		if err != nil {
			return err
		}
		k, err := autocopy.NewKey(args[0], folder)
		if err != nil {
			return err
		}
		if err := m.Disable(k); err != nil {
			return err
		}
		return a.print(k, "Copia automática desactivada: %s en %s\n", printable(k.Vault), destination(k.Folder))
	})
	return folderFlag(cmd, &folder)
}

func (a *app) autoListCommand() *cobra.Command {
	return a.command("list", "Muestra las copias automáticas", 0, 0, func(context.Context, []string) error {
		m, err := autoCopies()
		if err != nil {
			return err
		}
		jobs, err := m.Jobs()
		if err != nil {
			return err
		}
		type item struct {
			autocopy.Key
			Time *time.Time `json:"time"` // null si aún no se ha copiado.
		}
		list := []item{}
		var text strings.Builder
		for _, j := range jobs {
			i, last := item{Key: j.Key}, "sin copiar"
			if !j.Time.IsZero() {
				i.Time, last = &j.Time, j.Time.Local().Format("2006-01-02 15:04")
			}
			list = append(list, i)
			text.WriteString(last + "  " + printable(j.Vault) + "  ->  " + destination(j.Folder) + "\n")
		}
		if len(list) == 0 {
			a.note("No hay copias automáticas")
		}
		return a.print(map[string]any{"copies": list}, "%s", text.String())
	})
}

func (a *app) autoRunCommand() *cobra.Command {
	return a.command("run", "Pone al día todas las copias automáticas", 0, 0, func(ctx context.Context, _ []string) error {
		m, err := autoCopies()
		if err != nil {
			return err
		}
		jobs, err := m.Jobs()
		if err != nil {
			return err
		}
		type item struct {
			autocopy.Key
			Copied bool   `json:"copied"`
			Error  string `json:"error,omitempty"`
		}
		list := []item{}
		var text strings.Builder
		var failures error
		for _, j := range jobs {
			copied, err := m.Run(ctx, j.Key, true)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			i, result := item{Key: j.Key, Copied: copied}, "ya estaba al día"
			switch {
			case err != nil:
				// Un fallo no impide copiar los demás.
				failures = errors.Join(failures, err)
				i.Error, result = application.ErrorCode(err), "no se copió: "+printable(err.Error())
			case copied:
				result = "copiado"
			}
			list = append(list, i)
			text.WriteString(printable(j.Vault) + "  ->  " + destination(j.Folder) + ": " + result + "\n")
		}
		if len(list) == 0 {
			a.note("No hay copias automáticas")
		}
		if err := a.print(map[string]any{"copies": list}, "%s", text.String()); err != nil {
			return err
		}
		return failures
	})
}
