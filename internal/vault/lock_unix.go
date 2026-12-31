//go:build darwin || linux

package vault

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"github.com/1franky/secureVault/internal/domain"
)

// Lock impide que dos procesos usen a la vez lo que protege path. Si ya está en uso,
// devuelve ErrVaultBusy. El sistema libera el bloqueo si el proceso termina, aunque el
// archivo permanezca.
func Lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("bloquear Vault: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, domain.ErrVaultBusy
		}
		return nil, fmt.Errorf("bloquear Vault: %w", err)
	}
	return func() { _ = f.Close() }, nil
}
