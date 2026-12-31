package vault

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"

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
	const flags = windows.LOCKFILE_EXCLUSIVE_LOCK | windows.LOCKFILE_FAIL_IMMEDIATELY
	if err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, new(windows.Overlapped)); err != nil {
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, domain.ErrVaultBusy
		}
		return nil, fmt.Errorf("bloquear Vault: %w", err)
	}
	return func() { _ = f.Close() }, nil
}
