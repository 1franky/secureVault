package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/keys"
)

const lossWarning = "Si pierdes tus identidades y contraseñas, los datos no se podrán recuperar."

type keyInfo struct {
	Name      string `json:"name,omitempty"`
	File      string `json:"file,omitempty"`
	Recipient string `json:"recipient"`
}

func (a *app) keyCommand() *cobra.Command {
	cmd := a.group("key", "Gestiona tus identidades")
	cmd.AddCommand(a.keyGenerateCommand(), a.keyListCommand(), a.keyBackupCommand(), a.keyImportCommand())
	return cmd
}

func (a *app) keyGenerateCommand() *cobra.Command {
	var name, file string
	cmd := a.command("generate", "Crea una identidad", 0, 0, func(ctx context.Context, _ []string) error {
		id, err := crypto.GenerateIdentity()
		if err != nil {
			return err
		}
		if file != "" {
			password, err := a.newPassword(ctx, "Contraseña para proteger la identidad")
			if err != nil {
				return err
			}
			if err := keys.WriteBackup(ctx, file, id, password); err != nil {
				return err
			}
			a.note("%s Guarda una copia del archivo en otro lugar.", lossWarning)
			return a.print(keyInfo{File: file, Recipient: id.Recipient().String()}, "Identidad creada en %s\n", printable(file))
		}
		if err := keys.Save(name, id); err != nil {
			return err
		}
		a.note("%s Crea un respaldo con: securevault key backup --identity %s -o ARCHIVO", lossWarning, name)
		return a.print(keyInfo{Name: name, Recipient: id.Recipient().String()}, "Identidad %q creada\n", name)
	})
	cmd.Flags().StringVar(&name, "name", defaultIdentity, "nombre de la identidad")
	cmd.Flags().StringVar(&file, "file", "", "guarda la identidad en un archivo con contraseña, sin usar el almacén del sistema")
	cmd.MarkFlagsMutuallyExclusive("name", "file")
	return cmd
}

func (a *app) keyListCommand() *cobra.Command {
	return a.command("list", "Muestra las identidades guardadas", 0, 0, func(context.Context, []string) error {
		names, err := keys.List()
		if err != nil {
			return err
		}
		list := []keyInfo{}
		var text strings.Builder
		for _, name := range names {
			id, err := keys.Get(name)
			if err != nil {
				return err
			}
			list = append(list, keyInfo{Name: name, Recipient: id.Recipient().String()})
			fmt.Fprintf(&text, "%s\n", printable(name))
		}
		if len(list) == 0 {
			a.note("No hay identidades guardadas.")
		}
		return a.print(map[string]any{"identities": list}, "%s", text.String())
	})
}

func (a *app) keyBackupCommand() *cobra.Command {
	var name, output string
	cmd := a.command("backup", "Guarda un respaldo de una identidad, protegido con contraseña", 0, 0, func(ctx context.Context, _ []string) error {
		id, err := keys.Get(name)
		if err != nil {
			return err
		}
		password, err := a.newPassword(ctx, "Contraseña para el respaldo")
		if err != nil {
			return err
		}
		if err := keys.WriteBackup(ctx, output, id, password); err != nil {
			return err
		}
		a.note("Guárdalo en otro equipo o dispositivo. Para recuperarlo: securevault key import ARCHIVO")
		return a.print(keyInfo{Name: name, File: output, Recipient: id.Recipient().String()}, "Respaldo creado en %s\n", printable(output))
	})
	cmd.Flags().StringVar(&name, "identity", defaultIdentity, "nombre de la identidad")
	cmd.Flags().StringVarP(&output, "output", "o", "", "archivo de respaldo")
	_ = cmd.MarkFlagRequired("output")
	return cmd
}

func (a *app) keyImportCommand() *cobra.Command {
	var name string
	cmd := a.command("import ARCHIVO", "Recupera una identidad desde un respaldo", 1, 1, func(ctx context.Context, args []string) error {
		password, err := a.password(ctx, "Contraseña del respaldo")
		if err != nil {
			return err
		}
		id, err := keys.ReadBackup(args[0], password)
		if err != nil {
			return err
		}
		if err := keys.Save(name, id); err != nil {
			return err
		}
		return a.print(keyInfo{Name: name, Recipient: id.Recipient().String()}, "Identidad %q importada\n", name)
	})
	cmd.Flags().StringVar(&name, "name", defaultIdentity, "nombre con el que se guarda")
	return cmd
}
