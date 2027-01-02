package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/store"
)

const backupScheduleWorkerTick = 30 * time.Second

func defaultBackupSchedule() model.BackupSchedule {
	return model.BackupSchedule{
		Frequency:   "weekly",
		RunTime:     "03:00",
		DayOfMonth:  1,
		Timezone:    "UTC",
		Incremental: true,
		Scope: model.BackupScope{
			AllAccounts:        true,
			IncludeAttachments: true,
		},
	}
}

func (s *Service) GetBackupSchedule(ctx context.Context, principal model.Principal) (model.BackupSchedule, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.BackupSchedule{}, err
	}
	return s.loadBackupSchedule(ctx)
}

func (s *Service) loadBackupSchedule(ctx context.Context) (model.BackupSchedule, error) {
	result := defaultBackupSchedule()
	var (
		enabled          int
		scopeJSON        string
		incremental      int
		passphraseCipher []byte
		nextRunAt        string
		lastRunAt        string
		updatedAt        string
	)
	err := s.store.DB().QueryRowContext(ctx, `SELECT enabled, frequency, run_time, weekday, day_of_month, timezone,
		scope_json, incremental, passphrase_cipher, next_run_at, last_run_at, last_error, updated_at
		FROM backup_schedules WHERE id = 1`).Scan(
		&enabled, &result.Frequency, &result.RunTime, &result.Weekday, &result.DayOfMonth, &result.Timezone,
		&scopeJSON, &incremental, &passphraseCipher, &nextRunAt, &lastRunAt, &result.LastError, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return model.BackupSchedule{}, fmt.Errorf("loading backup schedule: %w", err)
	}
	result.Enabled = enabled == 1
	result.Incremental = incremental == 1
	result.PassphraseSet = len(passphraseCipher) > 0
	if scopeJSON != "" {
		if err := json.Unmarshal([]byte(scopeJSON), &result.Scope); err != nil {
			return model.BackupSchedule{}, fmt.Errorf("decoding backup schedule scope: %w", err)
		}
	}
	result.NextRunAt = parseOptionalTime(nextRunAt)
	result.LastRunAt = parseOptionalTime(lastRunAt)
	result.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return result, nil
}

func parseOptionalTime(value string) *time.Time {
	if value == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil
	}
	parsed = parsed.UTC()
	return &parsed
}

func (s *Service) UpdateBackupSchedule(
	ctx context.Context,
	principal model.Principal,
	input model.BackupScheduleInput,
) (model.BackupSchedule, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.BackupSchedule{}, err
	}
	if !validBackupFrequency(input.Frequency) {
		return model.BackupSchedule{}, invalidField("frequency", "Choose daily, weekly, or monthly.")
	}
	hour, minute, ok := parseClockTime(input.RunTime)
	if !ok {
		return model.BackupSchedule{}, invalidField("runTime", "Use a 24-hour time in HH:MM format.")
	}
	if input.Weekday < 0 || input.Weekday > 6 {
		return model.BackupSchedule{}, invalidField("weekday", "Choose a weekday between Sunday and Saturday.")
	}
	if input.DayOfMonth < 1 || input.DayOfMonth > 28 {
		return model.BackupSchedule{}, invalidField("dayOfMonth", "Choose a day between 1 and 28.")
	}
	location, err := time.LoadLocation(strings.TrimSpace(input.Timezone))
	if err != nil {
		return model.BackupSchedule{}, invalidField("timezone", "Choose a valid IANA time zone.")
	}
	if input.Passphrase != "" && len(input.Passphrase) < 8 {
		return model.BackupSchedule{}, invalidField("passphrase", "Use at least 8 characters for the backup encryption key.")
	}
	existing, err := s.loadBackupSchedule(ctx)
	if err != nil {
		return model.BackupSchedule{}, err
	}
	scope, err := s.store.NormalizeArchiveScope(ctx, store.ArchiveScope{
		From:               strings.TrimSpace(input.Scope.From),
		To:                 strings.TrimSpace(input.Scope.To),
		AccountIDs:         append([]string(nil), input.Scope.AccountIDs...),
		IncludeAttachments: input.Scope.IncludeAttachments,
	})
	if err != nil {
		return model.BackupSchedule{}, apperrors.WithDetails(apperrors.ErrInvalid, map[string]string{"reason": err.Error()})
	}
	encodedScope, err := json.Marshal(model.BackupScope{
		From:               scope.From,
		To:                 scope.To,
		AccountIDs:         scope.AccountIDs,
		AllAccounts:        scope.AllAccounts,
		IncludeAttachments: scope.IncludeAttachments,
	})
	if err != nil {
		return model.BackupSchedule{}, err
	}

	var sealedPassphrase []byte
	if input.ClearPassphrase {
		sealedPassphrase = nil
	} else if input.Passphrase != "" {
		sealedPassphrase, err = s.store.SealSecret([]byte(input.Passphrase))
		if err != nil {
			return model.BackupSchedule{}, fmt.Errorf("protecting scheduled backup passphrase: %w", err)
		}
	} else {
		err = s.store.DB().QueryRowContext(ctx, "SELECT passphrase_cipher FROM backup_schedules WHERE id = 1").Scan(&sealedPassphrase)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return model.BackupSchedule{}, fmt.Errorf("reading scheduled backup passphrase: %w", err)
		}
	}

	now := s.clock().UTC()
	nextRun := ""
	if input.Enabled {
		next := nextBackupRun(now, input.Frequency, hour, minute, input.Weekday, input.DayOfMonth, location)
		nextRun = formatTime(next)
	}
	updatedAt := formatTime(now)
	if _, err := s.store.DB().ExecContext(ctx, `INSERT INTO backup_schedules(
		id, enabled, frequency, run_time, weekday, day_of_month, timezone, scope_json, incremental,
		passphrase_cipher, next_run_at, last_run_at, last_error, updated_at
	) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?)
	ON CONFLICT(id) DO UPDATE SET
		enabled = excluded.enabled,
		frequency = excluded.frequency,
		run_time = excluded.run_time,
		weekday = excluded.weekday,
		day_of_month = excluded.day_of_month,
		timezone = excluded.timezone,
		scope_json = excluded.scope_json,
		incremental = excluded.incremental,
		passphrase_cipher = excluded.passphrase_cipher,
		next_run_at = excluded.next_run_at,
		last_run_at = excluded.last_run_at,
		last_error = excluded.last_error,
		updated_at = excluded.updated_at`,
		backupBoolInt(input.Enabled), input.Frequency, input.RunTime, input.Weekday, input.DayOfMonth,
		strings.TrimSpace(input.Timezone), string(encodedScope), backupBoolInt(input.Incremental),
		sealedPassphrase, nextRun, strOrEmpty(existing.LastRunAt), updatedAt,
	); err != nil {
		return model.BackupSchedule{}, fmt.Errorf("saving backup schedule: %w", err)
	}
	s.audit(ctx, principal, "backup.schedule.update", "backup-schedule", "backup", "succeeded", "")
	s.signalBackupWorker()
	return s.loadBackupSchedule(ctx)
}

func strOrEmpty(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return formatTime(*value)
}

func backupBoolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func validBackupFrequency(value string) bool {
	return value == "daily" || value == "weekly" || value == "monthly"
}

func parseClockTime(value string) (int, int, bool) {
	parsed, err := time.Parse("15:04", strings.TrimSpace(value))
	if err != nil {
		return 0, 0, false
	}
	return parsed.Hour(), parsed.Minute(), true
}

func nextBackupRun(
	now time.Time,
	frequency string,
	hour, minute, weekday, dayOfMonth int,
	location *time.Location,
) time.Time {
	localNow := now.In(location)
	candidate := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), hour, minute, 0, 0, location)
	switch frequency {
	case "daily":
		if !candidate.After(localNow) {
			candidate = candidate.AddDate(0, 0, 1)
		}
	case "weekly":
		delta := (weekday - int(candidate.Weekday()) + 7) % 7
		candidate = candidate.AddDate(0, 0, delta)
		if !candidate.After(localNow) {
			candidate = candidate.AddDate(0, 0, 7)
		}
	case "monthly":
		candidate = time.Date(localNow.Year(), localNow.Month(), dayOfMonth, hour, minute, 0, 0, location)
		if !candidate.After(localNow) {
			candidate = time.Date(localNow.Year(), localNow.Month()+1, dayOfMonth, hour, minute, 0, 0, location)
		}
	}
	return candidate.UTC()
}

func (s *Service) signalBackupWorker() {
	select {
	case s.backupSignal <- struct{}{}:
	default:
	}
}

func (s *Service) runBackupScheduleWorker(ctx context.Context) {
	s.processDueBackupSchedule(ctx)
	ticker := time.NewTicker(backupScheduleWorkerTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.backupSignal:
			s.processDueBackupSchedule(ctx)
		case <-ticker.C:
			s.processDueBackupSchedule(ctx)
		}
	}
}

func (s *Service) processDueBackupSchedule(ctx context.Context) {
	schedule, err := s.loadBackupSchedule(ctx)
	if err != nil || !schedule.Enabled || schedule.NextRunAt == nil || schedule.NextRunAt.After(s.clock()) {
		return
	}
	s.backupRunMu.Lock()
	defer s.backupRunMu.Unlock()
	schedule, err = s.loadBackupSchedule(ctx)
	if err != nil || !schedule.Enabled || schedule.NextRunAt == nil || schedule.NextRunAt.After(s.clock()) {
		return
	}
	_, runErr := s.executeScheduledBackup(ctx, schedule)
	s.recordBackupScheduleRun(ctx, schedule, runErr)
}

func (s *Service) RunBackupScheduleNow(ctx context.Context, principal model.Principal) (model.Backup, error) {
	if err := s.requireAdmin(principal); err != nil {
		return model.Backup{}, err
	}
	s.backupRunMu.Lock()
	defer s.backupRunMu.Unlock()
	schedule, err := s.loadBackupSchedule(ctx)
	if err != nil {
		return model.Backup{}, err
	}
	backup, runErr := s.executeScheduledBackup(ctx, schedule)
	s.recordBackupScheduleRun(ctx, schedule, runErr)
	return backup, runErr
}

func (s *Service) executeScheduledBackup(ctx context.Context, schedule model.BackupSchedule) (model.Backup, error) {
	passphrase := ""
	if schedule.PassphraseSet {
		var sealed []byte
		if err := s.store.DB().QueryRowContext(ctx, "SELECT passphrase_cipher FROM backup_schedules WHERE id = 1").Scan(&sealed); err != nil {
			return model.Backup{}, fmt.Errorf("reading scheduled backup passphrase: %w", err)
		}
		plaintext, err := s.store.OpenSecret(sealed)
		if err != nil {
			return model.Backup{}, fmt.Errorf("opening scheduled backup passphrase: %w", err)
		}
		passphrase = string(plaintext)
	}
	includeAttachments := schedule.Scope.IncludeAttachments
	return s.createBackup(ctx, s.UserPrincipal(), model.BackupCreateInput{
		From:               schedule.Scope.From,
		To:                 schedule.Scope.To,
		AccountIDs:         append([]string(nil), schedule.Scope.AccountIDs...),
		AllAccounts:        schedule.Scope.AllAccounts,
		IncludeAttachments: &includeAttachments,
		Incremental:        schedule.Incremental,
		Passphrase:         passphrase,
	})
}

func (s *Service) recordBackupScheduleRun(ctx context.Context, schedule model.BackupSchedule, runErr error) {
	now := s.clock().UTC()
	nextRun := ""
	if schedule.Enabled {
		location, err := time.LoadLocation(schedule.Timezone)
		if err == nil {
			hour, minute, _ := parseClockTime(schedule.RunTime)
			nextRun = formatTime(nextBackupRun(now, schedule.Frequency, hour, minute, schedule.Weekday, schedule.DayOfMonth, location))
		}
	}
	lastError := ""
	if runErr != nil {
		lastError = runErr.Error()
		if len(lastError) > 1024 {
			lastError = lastError[:1024]
		}
	}
	_, _ = s.store.DB().ExecContext(ctx, `UPDATE backup_schedules SET
		last_run_at = ?, next_run_at = ?, last_error = ?, updated_at = ? WHERE id = 1`,
		formatTime(now), nextRun, lastError, formatTime(now))
	if runErr != nil {
		s.audit(ctx, s.UserPrincipal(), "backup.schedule.run", "backup-schedule", "backup", "failed", lastError)
	} else {
		s.audit(ctx, s.UserPrincipal(), "backup.schedule.run", "backup-schedule", "backup", "succeeded", "")
	}
}

