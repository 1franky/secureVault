package domain

import "fmt"

// Mode indica qué credenciales permiten recuperar los datos.
type Mode string

const (
	// ModeIdentity protege con una identidad age.
	ModeIdentity Mode = "identity"
	// ModePassword protege con una contraseña.
	ModePassword Mode = "password"
	// ModeBoth permite recuperar con cualquiera de las dos credenciales.
	ModeBoth Mode = "both"
)

// ParseMode convierte un texto en Mode. Devuelve ErrInvalidMode si no coincide
// exactamente con un modo conocido.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(s); m {
	case ModeIdentity, ModePassword, ModeBoth:
		return m, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrInvalidMode, s)
	}
}
