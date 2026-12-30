// Package domain contiene los tipos y reglas de SecureVault. No depende de
// interfaces de usuario, almacenamiento ni proveedores externos.
package domain

import "errors"

// Errores de dominio. Las demás capas les añaden contexto con fmt.Errorf y %w,
// y quien los recibe los distingue con errors.Is. Ningún mensaje debe incluir
// contraseñas, claves ni contenido de archivos.
var (
	// ErrInvalidMode indica un modo de protección desconocido.
	ErrInvalidMode = errors.New("modo de protección no válido")
	// ErrInvalidCredential indica que la identidad o la contraseña no abre los datos.
	ErrInvalidCredential = errors.New("credencial incorrecta")
	// ErrCorrupted indica datos cifrados alterados, truncados o incompletos.
	ErrCorrupted = errors.New("datos cifrados dañados o alterados")
	// ErrDestinationExists indica que el destino existe y no se autorizó sobrescribirlo.
	ErrDestinationExists = errors.New("el destino ya existe")
	// ErrUnsafePath indica una ruta que saldría del directorio de destino.
	ErrUnsafePath = errors.New("ruta no segura")
)
