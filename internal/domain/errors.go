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
	// ErrInvalidKey indica una clave con un formato no válido.
	ErrInvalidKey = errors.New("formato de clave no válido")
	// ErrEmptyPassword indica que no se proporcionó una contraseña.
	ErrEmptyPassword = errors.New("la contraseña está vacía")
	// ErrCredentialMismatch indica que las credenciales no son las que exige el modo.
	ErrCredentialMismatch = errors.New("las credenciales no corresponden al modo de protección")
	// ErrInvalidCredential indica que la identidad o la contraseña no abre los datos.
	ErrInvalidCredential = errors.New("credencial incorrecta")
	// ErrCorrupted indica datos cifrados alterados, truncados o incompletos.
	ErrCorrupted = errors.New("datos cifrados dañados o alterados")
	// ErrDestinationExists indica que el destino existe y no se autorizó sobrescribirlo.
	ErrDestinationExists = errors.New("el destino ya existe")
	// ErrSameFile indica que el origen y el destino son el mismo archivo.
	ErrSameFile = errors.New("el origen y el destino son el mismo archivo")
	// ErrNotRegularFile indica un directorio, enlace o archivo especial donde se
	// esperaba un archivo regular.
	ErrNotRegularFile = errors.New("no es un archivo regular")
	// ErrSourceChanged indica que el origen cambió mientras se procesaba.
	ErrSourceChanged = errors.New("el archivo de origen cambió durante la operación")
	// ErrUnsafePath indica una ruta que saldría del directorio de destino o que
	// este sistema no puede representar.
	ErrUnsafePath = errors.New("ruta no segura o no admitida")
	// ErrNotVault indica que el directorio no es un Vault.
	ErrNotVault = errors.New("no es un Vault")
	// ErrUnsupportedVersion indica un formato de Vault que esta versión no conoce.
	ErrUnsupportedVersion = errors.New("versión de formato no compatible")
	// ErrEntryExists indica que el Vault ya contiene un elemento con ese nombre.
	ErrEntryExists = errors.New("el Vault ya contiene ese elemento")
	// ErrEntryNotFound indica que el Vault no contiene ese elemento.
	ErrEntryNotFound = errors.New("el Vault no contiene ese elemento")
	// ErrWeakPassword indica una contraseña nueva demasiado corta.
	ErrWeakPassword = errors.New("la contraseña debe tener al menos 12 caracteres")
	// ErrKeyExists indica que ya hay una identidad guardada con ese nombre.
	ErrKeyExists = errors.New("ya existe una identidad con ese nombre")
	// ErrKeyNotFound indica que no hay una identidad guardada con ese nombre.
	ErrKeyNotFound = errors.New("no hay una identidad guardada con ese nombre")
	// ErrVaultBusy indica que otra operación está modificando el Vault.
	ErrVaultBusy = errors.New("el Vault está en uso por otra operación")
	// ErrVaultInSource indica que se intentó guardar un Vault dentro de sí mismo.
	ErrVaultInSource = errors.New("la carpeta de origen contiene el propio Vault")
)
