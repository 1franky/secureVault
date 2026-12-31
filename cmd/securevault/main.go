// Command securevault es la interfaz de línea de comandos de SecureVault.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/1franky/secureVault/adapters/cli"
)

// version se sustituye al compilar con -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// Tras la primera señal se cancela con orden; la segunda termina el proceso.
	context.AfterFunc(ctx, stop)
	os.Exit(cli.Run(ctx, version, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
