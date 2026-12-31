package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/1franky/secureVault/internal/files"
	"github.com/1franky/secureVault/internal/keys"
)

func (a *app) doctorCommand() *cobra.Command {
	return a.command("doctor [CARPETA]", "Revisa el almacén de claves y busca temporales olvidados", 0, 1, func(_ context.Context, args []string) error {
		dir := "."
		if len(args) == 1 {
			dir = args[0]
		}
		var text strings.Builder
		value := map[string]any{"system": runtime.GOOS + "/" + runtime.GOARCH, "keyring": true}
		names, err := keys.List()
		switch {
		case err != nil:
			value["keyring"], value["keyring_error"] = false, err.Error()
			fmt.Fprintf(&text, "Almacén de claves: no disponible (%s)\n", printable(err.Error()))
			text.WriteString("  Alternativa: key generate --file ARCHIVO y la opción --identity-file\n")
		default:
			fmt.Fprintf(&text, "Almacén de claves: disponible, %d identidades\n", len(names))
		}
		value["identities"] = len(names)

		list, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		temps := []string{}
		for _, f := range list {
			if ok, _ := filepath.Match(files.TempPattern, f.Name()); ok {
				temps = append(temps, filepath.Join(dir, f.Name()))
			}
		}
		value["temporaries"] = temps
		if len(temps) == 0 {
			fmt.Fprintf(&text, "Temporales en %s: ninguno\n", printable(dir))
		} else {
			fmt.Fprintf(&text, "Temporales en %s: %d. Pueden contener datos sin cifrar.\n", printable(dir), len(temps))
			text.WriteString("  Elimínalos si no hay ninguna operación en curso:\n")
			for _, t := range temps {
				fmt.Fprintf(&text, "  %s\n", printable(t))
			}
		}
		return a.print(value, "%s", text.String())
	})
}
