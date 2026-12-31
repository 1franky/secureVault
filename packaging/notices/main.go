// Command notices reúne las licencias del código de terceros que se distribuye con
// SecureVault. Se ejecuta desde la raíz, con las dependencias de npm instaladas.
//
//	notices DESTINO
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var licenseName = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice)`)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("uso: notices DESTINO")
	}
	if err := run(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(dst string) error {
	dirs := map[string]string{} // Nombre y versión, y carpeta con la licencia.
	for _, goos := range []string{"darwin", "linux", "windows"} {
		cmd := exec.Command("go", "list", "-tags", "desktop production", "-deps", "-f",
			"{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}",
			"./cmd/securevault", "./cmd/securevault-desktop")
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=1")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("go list: %w", err)
		}
		for line := range strings.Lines(string(out)) {
			if name, dir, ok := strings.Cut(strings.TrimSpace(line), "\t"); ok {
				dirs[name] = dir
			}
		}
	}
	if err := addNPM(dirs); err != nil {
		return err
	}
	// El paquete de npm de Wails no incluye la licencia, que es la del proyecto.
	for name := range dirs {
		if strings.HasPrefix(name, "@wailsio/runtime ") {
			dirs[name] = findModule(dirs, "github.com/wailsapp/wails/v3 ")
		}
	}
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	dirs["Go "+strings.TrimPrefix(runtime.Version(), "go")] = strings.TrimSpace(string(root))

	var names []string
	for name := range dirs {
		names = append(names, name)
	}
	slices.Sort(names)
	var b bytes.Buffer
	b.WriteString("SecureVault incluye software de terceros con estas licencias.\n")
	for _, name := range names {
		text, err := licenses(dirs[name])
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Fprintf(&b, "\n%s\n%s\n%s\n\n%s", strings.Repeat("=", 80), name, strings.Repeat("=", 80), text)
	}
	return os.WriteFile(dst, b.Bytes(), 0o644)
}

func findModule(dirs map[string]string, prefix string) string {
	for name, dir := range dirs {
		if strings.HasPrefix(name, prefix) {
			return dir
		}
	}
	return ""
}

// addNPM añade las dependencias que forman parte de la interfaz compilada.
func addNPM(dirs map[string]string) error {
	const frontend = "desktop/frontend"
	data, err := os.ReadFile(filepath.Join(frontend, "package-lock.json"))
	if err != nil {
		return err
	}
	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
			Dev     bool   `json:"dev"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(data, &lock); err != nil {
		return err
	}
	for path, p := range lock.Packages {
		if path != "" && !p.Dev {
			dirs[strings.TrimPrefix(path, "node_modules/")+" "+p.Version] = filepath.Join(frontend, filepath.FromSlash(path))
		}
	}
	return nil
}

func licenses(dir string) (string, error) {
	list, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for _, f := range list {
		if f.IsDir() || !licenseName.MatchString(f.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return "", err
		}
		text.WriteString(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")) + "\n")
	}
	if text.Len() == 0 {
		return "", fmt.Errorf("no hay un archivo de licencia en %s", dir)
	}
	return text.String(), nil
}
