// Package cli implementa los comandos de securevault. Se describen en docs/cli.md.
package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type app struct {
	in          *bufio.Reader
	inTerminal  *os.File // nil si la entrada no es una terminal.
	out, errOut io.Writer
	showBar     bool

	json          bool
	passwordStdin bool
	started       bool // Los argumentos eran válidos y el comando empezó.
}

// Run ejecuta la CLI y devuelve el código de salida.
func Run(ctx context.Context, version string, args []string, in io.Reader, out, errOut io.Writer) int {
	a := &app{in: bufio.NewReader(in), out: out, errOut: errOut}
	if f, ok := in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		a.inTerminal = f
	}
	if f, ok := errOut.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		a.showBar = true
	}

	root := a.group("securevault", "Cifra archivos y carpetas en tu equipo")
	root.SilenceErrors, root.SilenceUsage = true, true
	root.CompletionOptions.HiddenDefaultCmd = true
	root.PersistentFlags().BoolVar(&a.json, "json", false, "muestra el resultado en JSON")
	root.PersistentFlags().BoolVar(&a.passwordStdin, "password-stdin", false, "lee las contraseñas de la entrada estándar, una por línea")
	root.AddCommand(
		a.versionCommand(version), a.doctorCommand(), a.keyCommand(), a.vaultCommand(),
		a.encryptCommand(), a.decryptCommand(), a.verifyCommand(),
		a.cloudCommand(), a.syncCommand(),
	)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(errOut)

	err := root.ExecuteContext(ctx)
	if err != nil && !a.started {
		err = usageError{err.Error()}
	}
	return a.fail(err)
}

// group crea un comando que solo agrupa otros.
func (a *app) group(use, short string) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short,
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("comando desconocido: %q; consulta %s --help", args[0], cmd.CommandPath())
			}
			return cmd.Help()
		},
	}
}

// command crea un comando que admite entre min y max argumentos; max -1 no limita.
func (a *app) command(use, short string, min, max int, run func(ctx context.Context, args []string) error) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) < min || (max >= 0 && len(args) > max) {
				return fmt.Errorf("número de argumentos incorrecto; uso: %s", cmd.UseLine())
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			a.started = true
			return run(cmd.Context(), args)
		},
	}
}

func (a *app) versionCommand(version string) *cobra.Command {
	return a.command("version", "Muestra la versión", 0, 0, func(context.Context, []string) error {
		return a.print(map[string]any{"version": version}, "securevault %s\n", version)
	})
}
