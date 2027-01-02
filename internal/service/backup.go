package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/store"
)

func backupFromArchive(file store.BackupArchiveFile) model.Backup {
	return model.Backup{
		Filename:    file.Filename,
		Size:        file.Size,
		Checksum:    file.Checksum,
		CreatedAt:   file.CreatedAt,
		Verified:    file.Verified,
		Encrypted:   file.Encrypted,
		Protected:   file.Protected,
		Incremental: file.Incremental,
		Full:        file.Full,
		SavedBytes:  file.SavedBytes,
		Scope: model.BackupScope{
			From:               file.Scope.From,
			To:                 file.Scope.To,
			AccountIDs:         append([]string(nil), file.Scope.AccountIDs...),
			AllAccounts:        file.Scope.AllAccounts,
			IncludeAttachments: file.Scope.IncludeAttachments,
		},
		Contents: model.BackupContents{
			Accounts:    file.Contents.Accounts,
			Messages:    file.Contents.Messages,
			Attachments: file.Contents.Attachments,
			Events:      file.Contents.Events,
			Contacts:    file.Contents.Contacts,
			Tasks:       file.Contents.Tasks,
		},
	}
}

func (s *Service) ListBackups(ctx context.Context, principal model.Principal) ([]model.Backup, error) {
	if err := s.requireAdmin(principal); err != nil {
		return nil, err
	}
	archives, err := s.store.ListBackupArchives()
	if err != nil {
		return nil, err
	}
	result := make([]model.Backup, 0, len(archives))
	for _, file := range archives {
		result = append(result, backupFromArchive(file))
	}
	legacy, err := s.store.ListBackups()
	if err != nil {
		return nil, err
	}
	for _, file := range legacy {
		result = append(result, model.Backup{
			Filename:  file.Filename,
			Size:      file.Size,
			Checksum:  file.Checksum,
			CreatedAt: file.CreatedAt,
			Verified:  file.Verified,
			Encrypted: true,
			Full:      true,
			Scope: model.BackupScope{
				AllAccounts:        true,
				IncludeAttachments: true,
			},
		})
	}
	return result, nil
}

// CreateBackup creates a complete workspace backup without a portable
// passphrase. Callers that need scoped, incremental, or protected backups use
// CreateBackupWithOptions.
func (s *Service) CreateBackup(ctx context.Context, principal model.Principal) (model.Backup, error) {
	return s.createBackup(ctx, principal, model.BackupCreateInput{Incremental: true})
}

func (s *Service) CreateBackupWithOptions(
	ctx context.Context,
	principal model.Principal,
	input model.BackupCreateInput,
) (model.Backup, error) {
	return s.createBackup(ctx, principal, input)
}

func (s *Service) createBackup(
	ctx context.Context,
	principal model.Principal,
	input model.BackupCreateInput,
) (model.Backup, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.Backup{}, err
	}
	if err := s.store.CheckIntegrity(ctx); err != nil {
		return model.Backup{}, fmt.Errorf("checking workspace before backup: %w", err)
	}
	includeAttachments := true
	if input.IncludeAttachments != nil {
		includeAttachments = *input.IncludeAttachments
	}
	file, err := s.store.CreateBackupArchive(ctx, store.ArchiveCreateOptions{
		Scope: store.ArchiveScope{
			From:               strings.TrimSpace(input.From),
			To:                 strings.TrimSpace(input.To),
			AccountIDs:         append([]string(nil), input.AccountIDs...),
			AllAccounts:        input.AllAccounts,
			IncludeAttachments: includeAttachments,
		},
		Incremental: input.Incremental,
		Passphrase:  input.Passphrase,
	})
	if err != nil {
		if isBackupInputError(err) {
			return model.Backup{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": err.Error()})
		}
		return model.Backup{}, err
	}
	if err := s.store.VerifyBackupArchive(ctx, file.Filename); err != nil {
		_ = s.store.DeleteBackupArchive(ctx, file.Filename)
		return model.Backup{}, fmt.Errorf("verifying newly created backup: %w", err)
	}
	file.Verified = true
	s.audit(ctx, principal, "backup.create", "backup", file.Filename, "succeeded", "")
	s.publish(principal, "backup.created", map[string]any{
		"filename": file.Filename,
		"size":     file.Size,
		"full":     file.Full,
	})
	return backupFromArchive(file), nil
}

func isBackupInputError(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "backup start date") ||
		strings.Contains(message, "backup end date") ||
		strings.Contains(message, "selected accounts") ||
		strings.Contains(message, "backup passphrase")
}

func (s *Service) VerifyBackup(ctx context.Context, principal model.Principal, filename string) error {
	if err := s.requireAdmin(principal); err != nil {
		return err
	}
	if strings.HasSuffix(filename, ".db") {
		if err := s.store.VerifyBackup(ctx, filename); err != nil {
			return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": "Backup could not be opened with this profile key or failed its integrity check."})
		}
	} else if err := s.store.VerifyBackupArchive(ctx, filename); err != nil {
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": "Backup integrity verification failed."})
	}
	s.audit(ctx, principal, "backup.verify", "backup", filename, "succeeded", "")
	return nil
}

// DeleteBackup removes a local snapshot. The live database is untouched.
func (s *Service) DeleteBackup(ctx context.Context, principal model.Principal, filename string) error {
	if err := s.requireAdmin(principal); err != nil {
		return err
	}
	var err error
	if strings.HasSuffix(filename, ".db") {
		err = s.store.DeleteBackup(filename)
	} else {
		err = s.store.DeleteBackupArchive(ctx, filename)
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return apperrors.ErrNotFound
		}
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": "The backup could not be removed."})
	}
	s.audit(ctx, principal, "backup.delete", "backup", filename, "succeeded", "")
	s.publish(principal, "backup.deleted", map[string]string{"filename": filename})
	return nil
}

// BackupPath is retained for legacy .db snapshots. Current archives are
// exported through ExportBackup so incremental repository objects become one
// self-contained portable file.
func (s *Service) BackupPath(principal model.Principal, filename string) (string, error) {
	if !principal.IsAdmin() {
		return "", apperrors.ErrForbidden
	}
	if !strings.HasSuffix(filename, ".db") {
		return "", errors.New("backup archive must be exported")
	}
	return s.store.BackupPath(filename)
}

func (s *Service) ExportBackup(
	ctx context.Context,
	principal model.Principal,
	filename, passphrase string,
	writer io.Writer,
) error {
	if err := s.requireAdmin(principal); err != nil {
		return err
	}
	if strings.HasSuffix(filename, ".db") {
		path, err := s.store.BackupPath(filename)
		if err != nil {
			return apperrors.ErrNotFound
		}
		file, err := os.Open(path)
		if err != nil {
			return apperrors.ErrNotFound
		}
		_, copyErr := io.Copy(writer, file)
		return errors.Join(copyErr, file.Close())
	}
	if err := s.store.ExportBackupArchive(ctx, filename, passphrase, writer); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return apperrors.ErrNotFound
		}
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": err.Error()})
	}
	s.audit(ctx, principal, "backup.export", "backup", filename, "succeeded", "")
	return nil
}

// BackupRestoreResult reports the restored snapshot and the safety snapshot
// written from the database state that was replaced.
type BackupRestoreResult struct {
	Restored     string            `json:"restored"`
	SafetyBackup model.Backup      `json:"safetyBackup"`
	Scope        model.BackupScope `json:"scope"`
	Full         bool              `json:"full"`
}

// RestoreBackup replaces or merges the live workspace with a local backup.
func (s *Service) RestoreBackup(
	ctx context.Context,
	principal model.Principal,
	filename string,
) (BackupRestoreResult, error) {
	return s.RestoreBackupWithPassphrase(ctx, principal, filename, "")
}

func (s *Service) RestoreBackupWithPassphrase(
	ctx context.Context,
	principal model.Principal,
	filename, passphrase string,
) (BackupRestoreResult, error) {
	if err := s.requireAdmin(principal); err != nil {
		return BackupRestoreResult{}, err
	}
	if strings.HasSuffix(filename, ".db") {
		safety, err := s.store.RestoreBackup(ctx, filename)
		if err != nil {
			return BackupRestoreResult{}, apperrors.WithDetails(
				apperrors.ErrInvalid,
				map[string]string{"reason": "The backup could not be restored with this profile key or failed its integrity check."},
			)
		}
		s.resetRuntimeAfterRestore()
		s.audit(ctx, principal, "backup.restore", "backup", filename, "succeeded", "")
		s.publish(principal, "backup.restored", map[string]string{
			"filename": filename, "safetyBackup": safety.Filename,
		})
		return BackupRestoreResult{
			Restored: filename,
			SafetyBackup: model.Backup{
				Filename: safety.Filename, Size: safety.Size, Checksum: safety.Checksum,
				CreatedAt: safety.CreatedAt, Verified: safety.Verified, Encrypted: true, Full: true,
				Scope: model.BackupScope{AllAccounts: true, IncludeAttachments: true},
			},
			Scope: model.BackupScope{AllAccounts: true, IncludeAttachments: true},
			Full:  true,
		}, nil
	}
	result, err := s.store.RestoreBackupArchive(ctx, filename, passphrase)
	if err != nil {
		return BackupRestoreResult{}, apperrors.WithDetails(
			apperrors.ErrInvalid,
			map[string]string{"reason": err.Error()},
		)
	}
	s.resetRuntimeAfterRestore()
	s.audit(ctx, principal, "backup.restore", "backup", filename, "succeeded", "")
	s.publish(principal, "backup.restored", map[string]string{
		"filename": filename, "safetyBackup": result.SafetyBackup.Filename,
	})
	return backupRestoreResult(filename, result), nil
}

func (s *Service) RestoreUploadedBackup(
	ctx context.Context,
	principal model.Principal,
	input io.Reader,
	passphrase, filename string,
) (BackupRestoreResult, error) {
	if err := s.requireAdmin(principal); err != nil {
		return BackupRestoreResult{}, err
	}
	result, err := s.store.RestoreUploadedBackup(ctx, input, passphrase)
	if err != nil {
		return BackupRestoreResult{}, apperrors.WithDetails(
			apperrors.ErrInvalid,
			map[string]string{"reason": err.Error()},
		)
	}
	s.resetRuntimeAfterRestore()
	if filename == "" {
		filename = "uploaded backup"
	}
	s.audit(ctx, principal, "backup.restore-upload", "backup", filename, "succeeded", "")
	s.publish(principal, "backup.restored", map[string]string{
		"filename": filename, "safetyBackup": result.SafetyBackup.Filename,
	})
	return backupRestoreResult(filename, result), nil
}

func backupRestoreResult(filename string, result store.RestoreArchiveResult) BackupRestoreResult {
	return BackupRestoreResult{
		Restored:     filename,
		SafetyBackup: backupFromArchive(result.SafetyBackup),
		Scope: model.BackupScope{
			From:               result.Scope.From,
			To:                 result.Scope.To,
			AccountIDs:         append([]string(nil), result.Scope.AccountIDs...),
			AllAccounts:        result.Scope.AllAccounts,
			IncludeAttachments: result.Scope.IncludeAttachments,
		},
		Full: result.Full,
	}
}

// resetRuntimeAfterRestore drops in-memory state that belongs to the replaced
// database: pending OAuth flows and mailbox watchers.
func (s *Service) resetRuntimeAfterRestore() {
	s.oauthMu.Lock()
	s.oauthFlows = make(map[string]*mailOAuthFlow)
	s.oauthMu.Unlock()
	s.watchMu.Lock()
	for accountID, cancel := range s.watchers {
		cancel()
		delete(s.watchers, accountID)
	}
	s.watchMu.Unlock()
	s.signalWorker()
}
