package service

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

func (s *Service) ListBackups(ctx context.Context, principal model.Principal) ([]model.Backup, error) {
	if err := s.requireAdmin(principal); err != nil {
		return nil, err
	}
	files, err := s.store.ListBackups()
	if err != nil {
		return nil, err
	}
	result := make([]model.Backup, 0, len(files))
	for _, file := range files {
		result = append(result, model.Backup{
			Filename: file.Filename, Size: file.Size, Checksum: file.Checksum,
			CreatedAt: file.CreatedAt, Verified: file.Verified, Encrypted: true,
		})
	}
	return result, nil
}

func (s *Service) CreateBackup(ctx context.Context, principal model.Principal) (model.Backup, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.Backup{}, err
	}
	if err := s.store.CheckIntegrity(ctx); err != nil {
		return model.Backup{}, fmt.Errorf("checking workspace before backup: %w", err)
	}
	file, err := s.store.CreateBackup(ctx)
	if err != nil {
		return model.Backup{}, err
	}
	if err := s.store.VerifyBackup(ctx, file.Filename); err != nil {
		return model.Backup{}, fmt.Errorf("verifying newly created backup: %w", err)
	}
	s.audit(ctx, principal, "backup.create", "backup", file.Filename, "succeeded", "")
	s.publish(principal, "backup.created", map[string]any{"filename": file.Filename, "size": file.Size})
	return model.Backup{
		Filename: file.Filename, Size: file.Size, Checksum: file.Checksum,
		CreatedAt: file.CreatedAt, Verified: true, Encrypted: true,
	}, nil
}

func (s *Service) VerifyBackup(ctx context.Context, principal model.Principal, filename string) error {
	if err := s.requireAdmin(principal); err != nil {
		return err
	}
	if err := s.store.VerifyBackup(ctx, filename); err != nil {
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": "Backup could not be opened with this profile key or failed its integrity check."})
	}
	s.audit(ctx, principal, "backup.verify", "backup", filename, "succeeded", "")
	return nil
}

// DeleteBackup removes a local snapshot from the backup directory. The live
// database is untouched.
func (s *Service) DeleteBackup(ctx context.Context, principal model.Principal, filename string) error {
	if err := s.requireAdmin(principal); err != nil {
		return err
	}
	if err := s.store.DeleteBackup(filename); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return apperrors.ErrNotFound
		}
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": "The backup could not be removed."})
	}
	s.audit(ctx, principal, "backup.delete", "backup", filename, "succeeded", "")
	s.publish(principal, "backup.deleted", map[string]string{"filename": filename})
	return nil
}

func (s *Service) BackupPath(principal model.Principal, filename string) (string, error) {
	if !principal.IsAdmin() {
		return "", apperrors.ErrForbidden
	}
	return s.store.BackupPath(filename)
}

// BackupRestoreResult reports the restored snapshot and the safety snapshot
// written from the database state that was replaced.
type BackupRestoreResult struct {
	Restored     string       `json:"restored"`
	SafetyBackup model.Backup `json:"safetyBackup"`
}

// RestoreBackup replaces the live database with a local snapshot.
func (s *Service) RestoreBackup(
	ctx context.Context,
	principal model.Principal,
	filename string,
) (BackupRestoreResult, error) {
	if err := s.requireAdmin(principal); err != nil {
		return BackupRestoreResult{}, err
	}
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
			CreatedAt: safety.CreatedAt, Verified: safety.Verified, Encrypted: true,
		},
	}, nil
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
