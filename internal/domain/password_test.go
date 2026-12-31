package domain

import (
	"errors"
	"testing"
)

func TestCheckNewPassword(t *testing.T) {
	for password, want := range map[string]error{
		"":             ErrEmptyPassword,
		"ñññññññññññ":  ErrWeakPassword, // 11 caracteres, 22 bytes.
		"ññññññññññññ": nil,
	} {
		if err := CheckNewPassword(password); !errors.Is(err, want) {
			t.Errorf("CheckNewPassword(%q) = %v, se esperaba %v", password, err, want)
		}
	}
}
