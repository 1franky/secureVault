package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/1franky/secureVault/internal/application"
	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/vault"
)

const (
	fileExt  = ".sv"
	vaultExt = ".svault"
)

func (a *app) encryptCommand() *cobra.Command {
	var c credentials
	var modeName, output string
	var overwrite bool
	cmd := a.command("encrypt RUTA", "Cifra un archivo o una carpeta", 1, 1, func(ctx context.Context, args []string) error {
		mode, err := domain.ParseMode(modeName)
		if err != nil {
			return err
		}
		src := args[0]
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		toVault := info.IsDir() || mode == domain.ModeBoth
		if toVault && overwrite {
			return usageError{"--overwrite solo se admite al cifrar un archivo sin Vault"}
		}
		dst := output
		if dst == "" {
			// Se resuelve la ruta para que "." o ".." tengan un nombre.
			if dst, err = filepath.Abs(src); err != nil {
				return err
			}
			if toVault {
				dst += vaultExt
			} else {
				dst += fileExt
			}
		}
		recipient, password, err := a.protect(ctx, c, mode)
		if err != nil {
			return err
		}

		total := info.Size()
		if info.IsDir() {
			total = 0
		}
		progressCtx, done := a.progress(ctx, total)
		if !toVault {
			err := application.EncryptFile(progressCtx, application.EncryptFileRequest{
				Source: src, Destination: dst, Overwrite: overwrite, Recipient: recipient, Password: password,
			})
			done()
			if err != nil {
				return err
			}
			return a.print(map[string]any{"output": dst, "type": "file"}, "Cifrado en %s\n", printable(dst))
		}
		report, err := application.EncryptToVault(progressCtx, application.EncryptToVaultRequest{
			Source: src, Destination: dst, Mode: mode, Recipient: recipient, Password: password,
		})
		done()
		if err != nil {
			return err
		}
		a.noteSkipped(report.Skipped)
		value := addResult(report)
		value["output"], value["type"] = dst, "vault"
		return a.print(value, "%d archivos (%s) cifrados en %s\n", report.Files, size(report.Bytes), printable(dst))
	})
	cmd.Flags().StringVar(&modeName, "mode", string(domain.ModeIdentity), "protección: identity, password o both")
	cmd.Flags().StringVarP(&output, "output", "o", "", "destino (por defecto, junto al original)")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "reemplaza el archivo de destino si existe")
	c.identityFlags(cmd)
	return cmd
}

// protect obtiene las credenciales con las que se protegerán datos nuevos.
func (a *app) protect(ctx context.Context, c credentials, mode domain.Mode) (recipient *crypto.Recipient, password string, err error) {
	if mode != domain.ModePassword {
		id, err := a.identity(ctx, c)
		if err != nil {
			return nil, "", err
		}
		recipient = id.Recipient()
	}
	if mode != domain.ModeIdentity {
		if password, err = a.newPassword(ctx, "Contraseña nueva"); err != nil {
			return nil, "", err
		}
	}
	return recipient, password, nil
}

func addResult(r vault.AddReport) map[string]any {
	return map[string]any{"files": r.Files, "bytes": r.Bytes, "skipped": append([]string{}, r.Skipped...)}
}

func (a *app) noteSkipped(skipped []string) {
	for _, s := range skipped {
		a.note("aviso: no se guardó %s (enlace o archivo especial)", printable(s))
	}
}

func (a *app) decryptCommand() *cobra.Command {
	var c credentials
	var output string
	var overwrite bool
	cmd := a.command("decrypt RUTA", "Descifra un archivo .sv o un Vault", 1, 1, func(ctx context.Context, args []string) error {
		src := args[0]
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		if info.IsDir() {
			if overwrite {
				return usageError{"un Vault siempre se restaura en una carpeta nueva; --overwrite no se admite"}
			}
			dst := output
			if dst == "" {
				dst = strings.TrimSuffix(filepath.Clean(src), vaultExt) + "-restaurado"
			}
			v, err := a.openVault(ctx, c, src)
			if err != nil {
				return err
			}
			progressCtx, done := a.progress(ctx, contentSize(v))
			err = v.Restore(progressCtx, dst)
			done()
			if err != nil {
				return err
			}
			return a.print(map[string]any{"output": dst, "type": "vault"}, "Restaurado en %s\n", printable(dst))
		}

		dst := output
		if dst == "" {
			trimmed, ok := strings.CutSuffix(src, fileExt)
			if !ok || filepath.Base(src) == fileExt {
				return usageError{"el archivo no termina en .sv; indica el destino con --output"}
			}
			dst = trimmed
		}
		id, password, err := a.openFile(ctx, c, src)
		if err != nil {
			return err
		}
		progressCtx, done := a.progress(ctx, info.Size())
		err = application.DecryptFile(progressCtx, application.DecryptFileRequest{
			Source: src, Destination: dst, Overwrite: overwrite, Identity: id, Password: password,
		})
		done()
		if err != nil {
			return err
		}
		return a.print(map[string]any{"output": dst, "type": "file"}, "Descifrado en %s\n", printable(dst))
	})
	cmd.Flags().StringVarP(&output, "output", "o", "", "destino")
	cmd.Flags().BoolVar(&overwrite, "overwrite", false, "reemplaza el archivo de destino si existe")
	c.openFlags(cmd)
	return cmd
}

func (a *app) openFile(ctx context.Context, c credentials, path string) (*crypto.Identity, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	byPassword, err := crypto.IsPasswordProtected(f)
	_ = f.Close()
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", path, err)
	}
	mode := domain.ModeIdentity
	if byPassword {
		mode = domain.ModePassword
	}
	return a.open(ctx, c, mode)
}

func (a *app) verifyCommand() *cobra.Command {
	var c credentials
	cmd := a.command("verify RUTA", "Comprueba que un archivo .sv o un Vault se puede recuperar", 1, 1, func(ctx context.Context, args []string) error {
		src := args[0]
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return a.verifyVault(ctx, c, src)
		}
		id, password, err := a.openFile(ctx, c, src)
		if err != nil {
			return err
		}
		progressCtx, done := a.progress(ctx, info.Size())
		err = application.VerifyFile(progressCtx, src, id, password)
		done()
		if err != nil {
			return err
		}
		return a.print(map[string]any{"type": "file", "files": 1, "damaged": []string{}}, "Correcto: el archivo se puede recuperar\n")
	})
	c.openFlags(cmd)
	return cmd
}

func (a *app) verifyVault(ctx context.Context, c credentials, dir string) error {
	v, err := a.openVault(ctx, c, dir)
	if err != nil {
		return err
	}
	progressCtx, done := a.progress(ctx, contentSize(v))
	report, err := v.Verify(progressCtx)
	done()
	if err != nil {
		return err
	}
	var text strings.Builder
	for _, p := range report.Damaged {
		fmt.Fprintf(&text, "dañado: %s\n", printable(p))
	}
	fmt.Fprintf(&text, "%d archivos recuperables, %d dañados\n", report.Files, len(report.Damaged))
	if report.Unreferenced > 0 {
		a.note("Hay %d restos de operaciones interrumpidas; no afectan a tus datos.", report.Unreferenced)
	}
	err = a.print(map[string]any{
		"type": "vault", "files": report.Files, "damaged": append([]string{}, report.Damaged...), "unreferenced": report.Unreferenced,
	}, "%s", text.String())
	if err == nil && len(report.Damaged) > 0 {
		err = fmt.Errorf("%d archivos no se pueden recuperar: %w", len(report.Damaged), domain.ErrCorrupted)
	}
	return err
}

func contentSize(v *vault.Vault) int64 {
	var total int64
	for _, e := range v.Entries() {
		total += e.Size
	}
	return total
}
