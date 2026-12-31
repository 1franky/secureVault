package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/1franky/secureVault/internal/cloud"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/vault"
)

// openBrowser es variable solo para las pruebas.
var openBrowser = cloud.OpenBrowser

func (a *app) cloudCommand() *cobra.Command {
	cmd := a.group("cloud", "Guarda y recupera Vaults en Google Drive")
	cmd.AddCommand(
		a.cloudLoginCommand(), a.cloudLogoutCommand(), a.cloudStatusCommand(),
		a.cloudListCommand(), a.cloudUploadCommand(), a.cloudDownloadCommand(),
	)
	return cmd
}

func (a *app) cloudLoginCommand() *cobra.Command {
	var client string
	cmd := a.command("login", "Inicia sesión en Google Drive con el navegador", 0, 0, func(ctx context.Context, _ []string) error {
		var data []byte
		if client != "" {
			var err error
			if data, err = os.ReadFile(client); err != nil {
				return err
			}
		}
		email, err := cloud.Login(ctx, data, func(url string) {
			// Siempre se muestra, también con --json: el navegador puede no abrirse.
			_, _ = fmt.Fprintf(a.errOut, "Continúa en el navegador. Si no se abre, visita:\n%s\n", url)
			_ = openBrowser(url)
		})
		if err != nil {
			return err
		}
		return a.print(map[string]any{"email": email}, "Sesión iniciada como %s\n", printable(email))
	})
	cmd.Flags().StringVar(&client, "client", "", "archivo JSON de credenciales de Google; solo hace falta la primera vez")
	return cmd
}

func (a *app) cloudLogoutCommand() *cobra.Command {
	return a.command("logout", "Cierra la sesión en este equipo", 0, 0, func(context.Context, []string) error {
		if err := cloud.Logout(); err != nil {
			return err
		}
		return a.print(map[string]any{"logged_in": false}, "Sesión cerrada en este equipo\n")
	})
}

func (a *app) cloudStatusCommand() *cobra.Command {
	return a.command("status", "Muestra la cuenta conectada", 0, 0, func(context.Context, []string) error {
		s, err := cloud.CurrentStatus()
		if err != nil {
			return err
		}
		text := "Sin sesión; usa cloud login"
		switch {
		case s.LoggedIn:
			text = "Conectado a Google Drive como " + printable(s.Email)
		case !s.Configured:
			text = "Sin configurar; usa cloud login --client ARCHIVO"
		}
		return a.print(map[string]any{"configured": s.Configured, "logged_in": s.LoggedIn, "email": s.Email}, "%s\n", text)
	})
}

func (a *app) cloudListCommand() *cobra.Command {
	return a.command("list", "Muestra los Vaults guardados en la nube", 0, 0, func(ctx context.Context, _ []string) error {
		c, err := cloud.Connect(ctx)
		if err != nil {
			return err
		}
		found, err := c.List(ctx)
		if err != nil {
			return err
		}
		type item struct {
			Name     string    `json:"name"`
			Created  time.Time `json:"created"`
			Complete bool      `json:"complete"`
			Files    int       `json:"files"`
			Bytes    int64     `json:"bytes"`
		}
		list := []item{}
		var text strings.Builder
		for _, v := range found {
			list = append(list, item{v.Name, v.Created, v.Complete, v.Files, v.Bytes})
			detail := size(v.Bytes)
			if !v.Complete {
				detail = "incompleto"
			}
			fmt.Fprintf(&text, "%s  %-10s  %s\n", v.Created.Local().Format("2006-01-02 15:04"), detail, printable(v.Name))
		}
		if len(list) == 0 {
			a.note("No hay Vaults en la nube")
		}
		return a.print(map[string]any{"vaults": list}, "%s", text.String())
	})
}

func (a *app) cloudUploadCommand() *cobra.Command {
	var replace bool
	cmd := a.command("upload VAULT", "Sube una copia de un Vault", 1, 1, func(ctx context.Context, args []string) error {
		list, err := vault.Files(args[0])
		if err != nil {
			return err
		}
		var total int64
		for _, f := range list {
			total += f.Size
		}
		c, err := cloud.Connect(ctx)
		if err != nil {
			return err
		}
		ctx, done := a.progress(ctx, total)
		r, err := c.Upload(ctx, args[0], replace)
		done()
		if err != nil {
			return err
		}
		if r.Resumed > 0 {
			a.note("Se retomó una subida anterior: %d de %d archivos ya estaban.", r.Resumed, r.Files)
		}
		return a.print(map[string]any{"name": r.Name, "files": r.Files, "bytes": r.Bytes, "resumed": r.Resumed},
			"%s guardado en la nube (%s)\n", printable(r.Name), size(r.Bytes))
	})
	cmd.Flags().BoolVar(&replace, "replace", false, "sustituye la copia existente, que va a la papelera de Drive")
	return cmd
}

func (a *app) cloudDownloadCommand() *cobra.Command {
	var output string
	cmd := a.command("download NOMBRE", "Descarga un Vault de la nube", 1, 1, func(ctx context.Context, args []string) error {
		c, err := cloud.Connect(ctx)
		if err != nil {
			return err
		}
		v, err := c.Find(ctx, args[0])
		if err != nil {
			return err
		}
		dst := output
		if dst == "" {
			// El nombre viene de la nube: no debe elegir otra carpeta.
			if dst = v.Name; filepath.Base(dst) != dst || !filepath.IsLocal(dst) || dst == "." {
				return fmt.Errorf("%q no sirve como nombre de carpeta; indica el destino con -o: %w", v.Name, domain.ErrUnsafePath)
			}
		}
		ctx, done := a.progress(ctx, v.Bytes)
		err = c.Download(ctx, v, dst)
		done()
		if err != nil {
			return err
		}
		a.note("Comprueba que puedes abrirlo con: securevault verify %s", printable(dst))
		return a.print(map[string]any{"output": dst, "files": v.Files, "bytes": v.Bytes}, "Vault descargado en %s\n", printable(dst))
	})
	cmd.Flags().StringVarP(&output, "output", "o", "", "carpeta de destino")
	return cmd
}
