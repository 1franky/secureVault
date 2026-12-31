package domain

import "unicode/utf8"

const minPasswordLength = 12

// CheckNewPassword comprueba una contraseña que se va a empezar a usar. No debe
// aplicarse al abrir datos ya existentes.
func CheckNewPassword(password string) error {
	if password == "" {
		return ErrEmptyPassword
	}
	if utf8.RuneCountInString(password) < minPasswordLength {
		return ErrWeakPassword
	}
	return nil
}
