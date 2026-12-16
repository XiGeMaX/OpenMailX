package service

import (
	"context"
	"fmt"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

func (s *Service) ListBackups(ctx context.Context, principal model.Principal) ([]model.Backup, error) {
	if err := s.require(principal, "backup.read"); err != nil {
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
	if err := s.require(principal, "backup.write"); err != nil {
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
	s.events.Publish("backup.created", map[string]any{"filename": file.Filename, "size": file.Size})
	return model.Backup{
		Filename: file.Filename, Size: file.Size, Checksum: file.Checksum,
		CreatedAt: file.CreatedAt, Verified: true, Encrypted: true,
	}, nil
}

func (s *Service) VerifyBackup(ctx context.Context, principal model.Principal, filename string) error {
	if err := s.require(principal, "backup.write"); err != nil {
		return err
	}
	if err := s.store.VerifyBackup(ctx, filename); err != nil {
		return apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": "Backup could not be opened with this profile key or failed its integrity check."})
	}
	s.audit(ctx, principal, "backup.verify", "backup", filename, "succeeded", "")
	return nil
}

func (s *Service) BackupPath(principal model.Principal, filename string) (string, error) {
	if principal.Kind != "user" {
		return "", apperrors.ErrForbidden
	}
	return s.store.BackupPath(filename)
}
