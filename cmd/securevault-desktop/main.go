//go:build desktop

// Command securevault-desktop es la aplicación de escritorio de SecureVault.
package main

import (
	"io/fs"
	"log"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/1franky/secureVault/adapters/desktop"
	"github.com/1franky/secureVault/desktop/frontend"
)

// version se sustituye al compilar con -ldflags "-X main.version=...".
var version = "dev"

const eventDropped = "files-dropped"

func init() {
	application.RegisterEvent[desktop.Progress](desktop.EventProgress)
	application.RegisterEvent[application.Void](desktop.EventLocked)
	application.RegisterEvent[application.Void](desktop.EventAutoCopy)
	application.RegisterEvent[[]string](eventDropped)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	assets, err := fs.Sub(frontend.Assets, "dist")
	if err != nil {
		return err
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	service := desktop.NewService(version, filepath.Join(configDir, "SecureVault"), func(event string, data any) {
		if data == nil {
			application.Get().Event.Emit(event)
			return
		}
		application.Get().Event.Emit(event, data)
	})

	// Wails no aplica Options.MarshalError a los métodos de los servicios.
	bound := application.NewServiceWithOptions(service, application.ServiceOptions{MarshalError: desktop.MarshalError})
	app := application.New(application.Options{
		Name:        "SecureVault",
		Description: "Cifra archivos y carpetas en tu equipo",
		Services:    []application.Service{bound},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		// Wails registra los errores, que pueden incluir nombres de archivos, y en
		// nivel de depuración también los argumentos, que pueden ser contraseñas.
		Logger: slog.New(slog.DiscardHandler),
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "SecureVault",
		Width:            1080,
		Height:           720,
		MinWidth:         820,
		MinHeight:        560,
		EnableFileDrop:   true,
		BackgroundColour: application.NewRGB(11, 14, 26),
		URL:              "/",
	})
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		app.Event.Emit(eventDropped, e.Context().DroppedFiles())
	})
	desktop.StartAutoCopies(service)
	return app.Run()
}
