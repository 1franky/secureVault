//go:build desktop

// Package frontend contiene la interfaz compilada de la aplicación de escritorio.
package frontend

import "embed"

// Assets requiere haber ejecutado antes npm run build.
//
//go:embed all:dist
var Assets embed.FS
