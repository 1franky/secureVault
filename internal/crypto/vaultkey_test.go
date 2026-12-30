package crypto

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/1franky/secureVault/internal/domain"
)

// Cada modo debe recuperar los mismos objetos con cada una de sus credenciales
// por separado.
func TestVaultKeyModes(t *testing.T) {
	user := newIdentity(t)
	tests := []struct {
		mode      domain.Mode
		recipient *Recipient
		password  string
	}{
		{domain.ModeIdentity, user.Recipient(), ""},
		{domain.ModePassword, nil, testPassword},
		{domain.ModeBoth, user.Recipient(), testPassword},
	}
	for _, tt := range tests {
		t.Run(string(tt.mode), func(t *testing.T) {
			key := newIdentity(t)
			var object bytes.Buffer
			if err := EncryptToRecipient(&object, strings.NewReader("contenido"), key.Recipient()); err != nil {
				t.Fatal(err)
			}
			wrapped, err := WrapVaultKey(key, tt.mode, tt.recipient, tt.password)
			if err != nil {
				t.Fatal(err)
			}
			if (wrapped.Identity != nil) != (tt.recipient != nil) || (wrapped.Password != nil) != (tt.password != "") {
				t.Fatal("las claves protegidas no corresponden al modo")
			}

			check := func(name string, got *Identity, err error) {
				t.Helper()
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				var dec bytes.Buffer
				if err := DecryptWithIdentity(&dec, bytes.NewReader(object.Bytes()), got); err != nil || dec.String() != "contenido" {
					t.Fatalf("%s: contenido = %q, error = %v", name, dec.String(), err)
				}
			}
			if wrapped.Identity != nil {
				got, err := UnwrapVaultKeyWithIdentity(wrapped.Identity, user)
				check("identidad", got, err)
			}
			if wrapped.Password != nil {
				got, err := UnwrapVaultKeyWithPassword(wrapped.Password, tt.password)
				check("contraseña", got, err)
			}
		})
	}
}

func TestWrapVaultKeyRejectsMismatch(t *testing.T) {
	key := newIdentity(t)
	r := newIdentity(t).Recipient()
	tests := []struct {
		name      string
		mode      domain.Mode
		recipient *Recipient
		password  string
		want      error
	}{
		{"modo desconocido", "otro", r, testPassword, domain.ErrInvalidMode},
		{"identity sin destinatario", domain.ModeIdentity, nil, "", domain.ErrCredentialMismatch},
		{"identity con contraseña", domain.ModeIdentity, r, testPassword, domain.ErrCredentialMismatch},
		{"password sin contraseña", domain.ModePassword, nil, "", domain.ErrCredentialMismatch},
		{"password con destinatario", domain.ModePassword, r, testPassword, domain.ErrCredentialMismatch},
		{"both sin contraseña", domain.ModeBoth, r, "", domain.ErrCredentialMismatch},
		{"both sin destinatario", domain.ModeBoth, nil, testPassword, domain.ErrCredentialMismatch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := WrapVaultKey(key, tt.mode, tt.recipient, tt.password)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, se esperaba %v", err, tt.want)
			}
			if got.Identity != nil || got.Password != nil {
				t.Fatal("se devolvió una clave protegida junto con el error")
			}
		})
	}
}

func TestUnwrapVaultKeyErrors(t *testing.T) {
	user := newIdentity(t)
	wrapped, err := WrapVaultKey(newIdentity(t), domain.ModeBoth, user.Recipient(), testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UnwrapVaultKeyWithIdentity(wrapped.Identity, newIdentity(t)); !errors.Is(err, domain.ErrInvalidCredential) {
		t.Errorf("otra identidad: error = %v", err)
	}
	if _, err := UnwrapVaultKeyWithPassword(wrapped.Password, "otra"); !errors.Is(err, domain.ErrInvalidCredential) {
		t.Errorf("otra contraseña: error = %v", err)
	}

	// Un archivo age válido cuyo contenido no es una clave.
	var notKey bytes.Buffer
	if err := EncryptToRecipient(&notKey, strings.NewReader("no es una clave"), user.Recipient()); err != nil {
		t.Fatal(err)
	}
	if _, err := UnwrapVaultKeyWithIdentity(notKey.Bytes(), user); !errors.Is(err, domain.ErrCorrupted) {
		t.Errorf("contenido no válido: error = %v", err)
	}
}
