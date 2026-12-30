// Command securevault es la interfaz de línea de comandos de SecureVault.
package main

import (
	"fmt"
	"io"
	"os"
)

// version se sustituye al compilar con -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "version" {
		if _, err := fmt.Fprintln(stdout, "securevault", version); err != nil {
			return 1
		}
		return 0
	}
	_, _ = fmt.Fprintln(stderr, "uso: securevault version")
	return 2
}
