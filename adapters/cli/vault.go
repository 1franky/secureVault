package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/1franky/secureVault/internal/application"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/vault"
)

func (a *app) vaultCommand() *cobra.Command {
	cmd := a.group("vault", "Gestiona Vaults")
	cmd.AddCommand(
		a.vaultCreateCommand(), a.vaultListCommand(), a.vaultInspectCommand(), a.vaultAddCommand(),
		a.vaultRemoveCommand(), a.vaultPasswordCommand(), a.vaultCleanCommand(),
	)
	return cmd
}

func (a *app) openVault(ctx context.Context, c credentials, dir string) (*vault.Vault, error) {
	mode, err := vault.Mode(dir)
	if err != nil {
		return nil, err
	}
	id, password, err := a.open(ctx, c, mode)
	if err != nil {
		return nil, err
	}
	if id != nil {
		return vault.OpenWithIdentity(dir, id)
	}
	return vault.OpenWithPassword(dir, password)
}

func (a *app) vaultCreateCommand() *cobra.Command {
	var c credentials
	var modeName string
	cmd := a.command("create NOMBRE", "Crea un Vault vacío", 1, 1, func(ctx context.Context, args []string) error {
		mode, err := domain.ParseMode(modeName)
		if err != nil {
			return err
		}
		dir := args[0]
		if filepath.Ext(dir) != application.VaultExt {
			dir += application.VaultExt
		}
		recipient, password, err := a.protect(ctx, c, mode)
		if err != nil {
			return err
		}
		if _, err := vault.Create(ctx, dir, mode, recipient, password); err != nil {
			return err
		}
		return a.print(map[string]any{"output": dir, "mode": mode}, "Vault creado en %s\n", printable(dir))
	})
	cmd.Flags().StringVar(&modeName, "mode", string(domain.ModeIdentity), "protección: identity, password o both")
	c.identityFlags(cmd)
	return cmd
}

func (a *app) vaultListCommand() *cobra.Command {
	return a.command("list [CARPETA]", "Muestra los Vaults de una carpeta", 0, 1, func(_ context.Context, args []string) error {
		dir := "."
		if len(args) == 1 {
			dir = args[0]
		}
		found, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		type item struct {
			Path string      `json:"path"`
			Mode domain.Mode `json:"mode"`
		}
		list := []item{}
		var text strings.Builder
		for _, f := range found {
			p := filepath.Join(dir, f.Name())
			if !vault.IsVault(p) {
				continue
			}
			mode, err := vault.Mode(p)
			if err != nil {
				a.note("aviso: %s", printable(err.Error()))
				continue
			}
			list = append(list, item{p, mode})
			fmt.Fprintf(&text, "%-10s %s\n", mode, printable(p))
		}
		if len(list) == 0 {
			a.note("No hay Vaults en %s", printable(dir))
		}
		return a.print(map[string]any{"vaults": list}, "%s", text.String())
	})
}

func (a *app) vaultInspectCommand() *cobra.Command {
	var c credentials
	cmd := a.command("inspect VAULT", "Muestra el contenido de un Vault", 1, 1, func(ctx context.Context, args []string) error {
		v, err := a.openVault(ctx, c, args[0])
		if err != nil {
			return err
		}
		entries := v.Entries()
		var text strings.Builder
		count := 0
		for _, e := range entries {
			if e.IsDir() {
				fmt.Fprintf(&text, "%10s  %s/\n", "", printable(e.Path))
				continue
			}
			count++
			fmt.Fprintf(&text, "%10s  %s\n", size(e.Size), printable(e.Path))
		}
		total := v.Size()
		fmt.Fprintf(&text, "%d archivos, %s\n", count, size(total))
		if entries == nil {
			entries = []vault.Entry{}
		}
		return a.print(map[string]any{"entries": entries, "files": count, "bytes": total}, "%s", text.String())
	})
	c.openFlags(cmd)
	return cmd
}

func (a *app) vaultAddCommand() *cobra.Command {
	var c credentials
	var replace bool
	cmd := a.command("add VAULT RUTA...", "Añade archivos o carpetas a un Vault", 2, -1, func(ctx context.Context, args []string) error {
		v, err := a.openVault(ctx, c, args[0])
		if err != nil {
			return err
		}
		var total vault.AddReport
		for i, src := range args[1:] {
			progressCtx, done := a.progress(ctx, 0)
			report, err := v.Add(progressCtx, src, replace)
			done()
			if err != nil {
				if i > 0 {
					return fmt.Errorf("se añadieron %d de %d elementos: %w", i, len(args)-1, err)
				}
				return err
			}
			a.noteSkipped(report.Skipped)
			total.Files += report.Files
			total.Bytes += report.Bytes
			total.Skipped = append(total.Skipped, report.Skipped...)
		}
		return a.print(addResult(total), "%d archivos (%s) añadidos\n", total.Files, size(total.Bytes))
	})
	cmd.Flags().BoolVar(&replace, "replace", false, "sustituye los elementos que ya existan con el mismo nombre")
	c.openFlags(cmd)
	return cmd
}

func (a *app) vaultRemoveCommand() *cobra.Command {
	var c credentials
	var yes bool
	cmd := a.command("remove VAULT ELEMENTO", "Quita un archivo o una carpeta de un Vault", 2, 2, func(ctx context.Context, args []string) error {
		v, err := a.openVault(ctx, c, args[0])
		if err != nil {
			return err
		}
		entry := strings.TrimSuffix(args[1], "/")
		if err := a.confirm(ctx, yes, fmt.Sprintf("¿Eliminar %s del Vault de forma definitiva?", printable(entry))); err != nil {
			return err
		}
		n, err := v.Remove(ctx, entry)
		if err != nil {
			return err
		}
		return a.print(map[string]any{"files": n}, "%d archivos quitados\n", n)
	})
	cmd.Flags().BoolVar(&yes, "yes", false, "no pide confirmación")
	c.openFlags(cmd)
	return cmd
}

func (a *app) vaultPasswordCommand() *cobra.Command {
	var c credentials
	cmd := a.command("password VAULT", "Cambia la contraseña de un Vault", 1, 1, func(ctx context.Context, args []string) error {
		v, err := a.openVault(ctx, c, args[0])
		if err != nil {
			return err
		}
		password, err := a.newPassword(ctx, "Contraseña nueva")
		if err != nil {
			return err
		}
		if err := v.ChangePassword(ctx, password); err != nil {
			return err
		}
		a.note("Las copias anteriores del Vault se siguen abriendo con la contraseña antigua.")
		return a.print(map[string]any{"changed": true}, "Contraseña cambiada\n")
	})
	c.openFlags(cmd)
	return cmd
}

func (a *app) vaultCleanCommand() *cobra.Command {
	var c credentials
	var yes bool
	cmd := a.command("clean VAULT", "Elimina los restos de operaciones interrumpidas", 1, 1, func(ctx context.Context, args []string) error {
		v, err := a.openVault(ctx, c, args[0])
		if err != nil {
			return err
		}
		a.note("Si un servicio de nube repuso una versión anterior del Vault, estos restos pueden ser tus archivos más recientes.")
		if err := a.confirm(ctx, yes, "¿Eliminar los objetos que no figuran en el Vault?"); err != nil {
			return err
		}
		n, err := v.Clean()
		if err != nil {
			return err
		}
		return a.print(map[string]any{"removed": n}, "%d restos eliminados\n", n)
	})
	cmd.Flags().BoolVar(&yes, "yes", false, "no pide confirmación")
	c.openFlags(cmd)
	return cmd
}
