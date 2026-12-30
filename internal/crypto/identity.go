package crypto

import (
	"fmt"
	"io"

	"filippo.io/age"

	"github.com/1franky/secureVault/internal/domain"
)

// Identity es una clave privada híbrida poscuántica de age. Al imprimirla con
// fmt no muestra el secreto; para obtenerlo hay que llamar a Secret.
type Identity struct {
	identity *age.HybridIdentity
}

// GenerateIdentity crea una identidad aleatoria.
func GenerateIdentity() (*Identity, error) {
	i, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, fmt.Errorf("generar identidad: %w", err)
	}
	return &Identity{i}, nil
}

// ParseIdentity lee una identidad con el formato AGE-SECRET-KEY-PQ-1. El error
// no incluye el texto recibido ni el detalle de age, porque puede ser un secreto.
func ParseIdentity(s string) (*Identity, error) {
	i, err := age.ParseHybridIdentity(s)
	if err != nil {
		return nil, fmt.Errorf("identidad: %w", domain.ErrInvalidKey)
	}
	return &Identity{i}, nil
}

// Recipient devuelve la clave pública correspondiente.
func (i *Identity) Recipient() *Recipient {
	return &Recipient{i.identity.Recipient()}
}

// Secret devuelve la clave privada en texto. No debe registrarse ni guardarse
// sin cifrar.
func (i *Identity) Secret() string {
	return i.identity.String()
}

// Format implementa fmt.Formatter para ocultar el secreto con cualquier verbo.
func (Identity) Format(s fmt.State, _ rune) {
	_, _ = io.WriteString(s, "[identidad privada]")
}

// Recipient es la clave pública para la que se cifran los datos.
type Recipient struct {
	recipient *age.HybridRecipient
}

// ParseRecipient lee una clave pública con el formato age1pq1.
func ParseRecipient(s string) (*Recipient, error) {
	r, err := age.ParseHybridRecipient(s)
	if err != nil {
		// El usuario pudo pegar aquí su clave privada: no se incluye el detalle.
		return nil, fmt.Errorf("destinatario: %w", domain.ErrInvalidKey)
	}
	return &Recipient{r}, nil
}

// String devuelve la clave pública en texto.
func (r *Recipient) String() string {
	return r.recipient.String()
}
