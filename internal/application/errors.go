package application

import (
	"context"
	"errors"
	"io/fs"

	"github.com/1franky/secureVault/internal/domain"
)

// errorCodes son identificadores estables para scripts y para la aplicación de
// escritorio. Están documentados en docs/cli.md.
var errorCodes = []struct {
	err  error
	code string
}{
	{context.Canceled, "canceled"},
	{domain.ErrEmptyPassword, "empty_password"},
	{domain.ErrWeakPassword, "weak_password"},
	{domain.ErrInvalidMode, "invalid_mode"},
	{domain.ErrInvalidCredential, "invalid_credential"},
	{domain.ErrCredentialMismatch, "credential_mismatch"},
	{domain.ErrKeyNotFound, "key_not_found"},
	{domain.ErrCorrupted, "corrupted"},
	{domain.ErrUnsupportedVersion, "unsupported_version"},
	{domain.ErrDestinationExists, "destination_exists"},
	{domain.ErrEntryExists, "entry_exists"},
	{domain.ErrKeyExists, "key_exists"},
	{domain.ErrVaultBusy, "vault_busy"},
	{domain.ErrNotVault, "not_vault"},
	{domain.ErrEntryNotFound, "entry_not_found"},
	{domain.ErrCloudClient, "cloud_client"},
	{domain.ErrCloudLogin, "cloud_login"},
	{domain.ErrCloudNotFound, "cloud_not_found"},
	{domain.ErrCloudFull, "cloud_full"},
	{domain.ErrCloudUnavailable, "cloud_unavailable"},
	{domain.ErrCopyConflict, "copy_conflict"},
	{domain.ErrCopyIncomplete, "copy_incomplete"},
	{domain.ErrSyncActive, "sync_active"},
	{domain.ErrSyncFolder, "sync_folder"},
	{domain.ErrSyncRestored, "sync_restored"},
	{fs.ErrNotExist, "not_found"},
}

// ErrorCode devuelve el identificador de err, o "error" si no tiene uno propio.
func ErrorCode(err error) string {
	for _, c := range errorCodes {
		if errors.Is(err, c.err) {
			return c.code
		}
	}
	return "error"
}
