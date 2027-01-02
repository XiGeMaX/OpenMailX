package service

import (
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/model"
)

func TestBackupScheduleRunsAndProtectsScheduledBackup(t *testing.T) {
	app := newTestService(t, true)
	input := model.BackupScheduleInput{
		Enabled:     true,
		Frequency:   "daily",
		RunTime:     "03:15",
		Weekday:     1,
		DayOfMonth:  1,
		Timezone:    "UTC",
		Incremental: true,
		Scope: model.BackupScope{
			AllAccounts:        true,
			IncludeAttachments: true,
		},
		Passphrase: "scheduled-backup-key",
	}
	saved, err := app.UpdateBackupSchedule(t.Context(), app.UserPrincipal(), input)
	requireNoError(t, err)
	if !saved.Enabled || !saved.PassphraseSet || saved.NextRunAt == nil {
		t.Fatalf("saved schedule = %+v", saved)
	}
	if !saved.NextRunAt.After(testEpoch) {
		t.Fatalf("next run = %s, want after %s", saved.NextRunAt, testEpoch)
	}

	app.clock = func() time.Time { return saved.NextRunAt.Add(time.Second) }
	app.processDueBackupSchedule(t.Context())

	schedule, err := app.GetBackupSchedule(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if schedule.LastRunAt == nil || schedule.LastError != "" {
		t.Fatalf("schedule after run = %+v", schedule)
	}
	backups, err := app.ListBackups(t.Context(), app.UserPrincipal())
	requireNoError(t, err)
	if len(backups) != 1 || !backups[0].Protected || !backups[0].Full {
		t.Fatalf("scheduled backups = %+v", backups)
	}

	preserved, err := app.UpdateBackupSchedule(t.Context(), app.UserPrincipal(), model.BackupScheduleInput{
		Enabled:     false,
		Frequency:   "daily",
		RunTime:     "03:15",
		Weekday:     1,
		DayOfMonth:  1,
		Timezone:    "UTC",
		Incremental: true,
		Scope: model.BackupScope{
			AllAccounts:        true,
			IncludeAttachments: true,
		},
	})
	requireNoError(t, err)
	if !preserved.PassphraseSet || preserved.NextRunAt != nil {
		t.Fatalf("disabled schedule did not preserve key: %+v", preserved)
	}
}

func TestNextBackupRunHandlesDailyWeeklyAndMonthly(t *testing.T) {
	now := time.Date(2026, time.January, 31, 15, 0, 0, 0, time.UTC)
	location := time.UTC
	if got := nextBackupRun(now, "daily", 3, 0, 0, 1, location); !got.Equal(time.Date(2026, time.February, 1, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("daily next run = %s", got)
	}
	if got := nextBackupRun(now, "weekly", 3, 0, 1, 1, location); !got.Equal(time.Date(2026, time.February, 2, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("weekly next run = %s", got)
	}
	if got := nextBackupRun(now, "monthly", 3, 0, 0, 15, location); !got.Equal(time.Date(2026, time.February, 15, 3, 0, 0, 0, time.UTC)) {
		t.Fatalf("monthly next run = %s", got)
	}
}
