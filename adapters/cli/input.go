package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/1franky/secureVault/internal/crypto"
	"github.com/1franky/secureVault/internal/domain"
	"github.com/1franky/secureVault/internal/keys"
)

const defaultIdentity = "default"

// password pide una contraseña existente. Nunca se acepta como argumento, porque
// quedaría en el historial y en la lista de procesos.
func (a *app) password(ctx context.Context, prompt string) (string, error) {
	var password string
	var err error
	switch {
	case a.passwordStdin:
		password, err = wait(ctx, a.readLine)
		if errors.Is(err, io.EOF) {
			return "", usageError{"falta una contraseña en la entrada estándar"}
		}
	case a.inTerminal != nil:
		fd := int(a.inTerminal.Fd())
		state, stateErr := term.GetState(fd)
		if stateErr != nil {
			return "", fmt.Errorf("preparar terminal: %w", stateErr)
		}
		_, _ = fmt.Fprintf(a.errOut, "%s: ", prompt)
		password, err = wait(ctx, func() (string, error) {
			b, err := term.ReadPassword(fd)
			return string(b), err
		})
		if ctx.Err() != nil {
			_ = term.Restore(fd, state) // La lectura pendiente dejó el eco desactivado.
		}
		_, _ = fmt.Fprintln(a.errOut)
	default:
		return "", usageError{"no hay una terminal para pedir la contraseña; usa --password-stdin"}
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("leer contraseña: %w", err)
	}
	if password == "" {
		return "", domain.ErrEmptyPassword
	}
	return password, nil
}

// newPassword pide una contraseña nueva y, en una terminal, su confirmación.
func (a *app) newPassword(ctx context.Context, prompt string) (string, error) {
	password, err := a.password(ctx, prompt)
	if err != nil {
		return "", err
	}
	if err := domain.CheckNewPassword(password); err != nil {
		return "", err
	}
	if !a.passwordStdin {
		again, err := a.password(ctx, "Repite la contraseña")
		if err != nil {
			return "", err
		}
		if again != password {
			return "", usageError{"las contraseñas no coinciden"}
		}
	}
	return password, nil
}

// confirm pide permiso para una operación que elimina datos.
func (a *app) confirm(ctx context.Context, yes bool, question string) error {
	if yes {
		return nil
	}
	if a.inTerminal == nil {
		return usageError{"esta operación elimina datos; confírmala con --yes"}
	}
	_, _ = fmt.Fprintf(a.errOut, "%s [s/N]: ", question)
	answer, err := wait(ctx, a.readLine)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if s := strings.ToLower(strings.TrimSpace(answer)); s != "s" && s != "sí" && s != "si" {
		return context.Canceled
	}
	return nil
}

func (a *app) readLine() (string, error) {
	line, err := a.in.ReadString('\n')
	if err == io.EOF && line != "" {
		err = nil
	}
	return strings.TrimRight(line, "\r\n"), err
}

// wait permite cancelar una lectura bloqueada.
func wait(ctx context.Context, read func() (string, error)) (string, error) {
	type result struct {
		s   string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		s, err := read()
		ch <- result{s, err}
	}()
	select {
	case r := <-ch:
		return r.s, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// credentials son las opciones para elegir con qué abrir o proteger los datos.
type credentials struct {
	with, identity, identityFile string
}

func (c *credentials) identityFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&c.identity, "identity", defaultIdentity, "nombre de la identidad guardada")
	cmd.Flags().StringVar(&c.identityFile, "identity-file", "", "usa un respaldo de identidad en lugar del almacén del sistema")
	cmd.MarkFlagsMutuallyExclusive("identity", "identity-file")
}

func (c *credentials) openFlags(cmd *cobra.Command) {
	c.identityFlags(cmd)
	cmd.Flags().StringVar(&c.with, "with", "", "credencial para abrir: identity o password (por defecto, automática)")
}

func (a *app) identity(ctx context.Context, c credentials) (*crypto.Identity, error) {
	if c.identityFile == "" {
		return keys.Get(c.identity)
	}
	password, err := a.password(ctx, "Contraseña del respaldo de identidad")
	if err != nil {
		return nil, err
	}
	return keys.ReadBackup(c.identityFile, password)
}

// open obtiene la credencial para abrir datos protegidos con mode: una identidad
// o una contraseña, nunca ambas.
func (a *app) open(ctx context.Context, c credentials, mode domain.Mode) (*crypto.Identity, string, error) {
	with := domain.Mode(c.with)
	switch {
	case with == domain.ModeIdentity || with == domain.ModePassword:
		if mode != domain.ModeBoth && mode != with {
			return nil, "", fmt.Errorf("los datos requieren %s: %w", mode, domain.ErrCredentialMismatch)
		}
	case with != "":
		return nil, "", usageError{"--with solo admite identity o password"}
	case mode != domain.ModeBoth:
		with = mode
	default:
		with = domain.ModeIdentity
		if c.identityFile == "" {
			if _, err := keys.Get(c.identity); err != nil {
				a.note("No se pudo usar la identidad %q; se usará la contraseña.", c.identity)
				with = domain.ModePassword
			}
		}
	}
	if with == domain.ModeIdentity {
		id, err := a.identity(ctx, c)
		return id, "", err
	}
	password, err := a.password(ctx, "Contraseña")
	return nil, password, err
}
