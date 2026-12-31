package domain

import (
	"errors"
	"testing"
)

func TestParseMode(t *testing.T) {
	for _, want := range []Mode{ModeIdentity, ModePassword, ModeBoth} {
		t.Run(string(want), func(t *testing.T) {
			got, err := ParseMode(string(want))
			if err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if got != want {
				t.Fatalf("ParseMode() = %q, se esperaba %q", got, want)
			}
		})
	}
}

func TestParseModeInvalid(t *testing.T) {
	for _, in := range []string{"", "Both", " identity", "none"} {
		t.Run(in, func(t *testing.T) {
			got, err := ParseMode(in)
			if !errors.Is(err, ErrInvalidMode) {
				t.Fatalf("error = %v, se esperaba ErrInvalidMode", err)
			}
			if got != "" {
				t.Fatalf("modo = %q, se esperaba vacío", got)
			}
		})
	}
}
