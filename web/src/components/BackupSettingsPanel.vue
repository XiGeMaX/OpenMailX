<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArchiveRestore,
  CalendarClock,
  CheckCircle2,
  Clock3,
  DatabaseBackup,
  Download,
  FileArchive,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  Play,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Upload,
} from "lucide-vue-next";
import { api } from "../api";
import type {
  Backup,
  BackupRestoreResult,
  BackupSchedule,
  BackupScheduleInput,
  BackupScope,
} from "../types";
import {
  addToast,
  errorMessage,
  reloadSettings,
  restoreBackup,
  restoreUploadedBackup,
  state,
} from "../workspace";

const emit = defineEmits<{ changed: [] }>();
const { t } = useI18n();

const weekdayOptions = [
  { value: 1, key: "monday" },
  { value: 2, key: "tuesday" },
  { value: 3, key: "wednesday" },
  { value: 4, key: "thursday" },
  { value: 5, key: "friday" },
  { value: 6, key: "saturday" },
  { value: 0, key: "sunday" },
];

const manual = reactive({
  from: "",
  to: "",
  allAccounts: true,
  accountIds: [] as string[],
  includeAttachments: true,
  incremental: true,
  usePassphrase: false,
  passphrase: "",
  confirmation: "",
});

const schedule = reactive({
  enabled: false,
  frequency: "weekly" as BackupSchedule["frequency"],
  runTime: "03:00",
  weekday: 1,
  dayOfMonth: 1,
  timezone: "UTC",
  from: "",
  to: "",
  allAccounts: true,
  accountIds: [] as string[],
  includeAttachments: true,
  incremental: true,
  passphraseSet: false,
  passphrase: "",
  usePassphrase: false,
  nextRunAt: "",
  lastRunAt: "",
  lastError: "",
});

const loadingSchedule = ref(true);
const savingSchedule = ref(false);
const runningSchedule = ref(false);
const creating = ref(false);
const verifying = ref("");
const downloading = ref("");
const deleting = ref("");
const restoring = ref("");
const restoreCandidate = ref("");
const restorePassphrase = ref("");
const deleteCandidate = ref("");
const downloadCandidate = ref("");
const downloadPassphrase = ref("");
const uploadFile = ref<File | null>(null);
const uploadPassphrase = ref("");
const uploading = ref(false);

const accounts = computed(() => state.accounts);
const backups = computed(() => state.backups);
const selectedManualAccounts = computed(() =>
  manual.allAccounts ? [] : manual.accountIds.filter((id) => accounts.value.some((account) => account.id === id)),
);

function accountName(accountId: string): string {
  return accounts.value.find((account) => account.id === accountId)?.name || accountId;
}

function fileSize(value: number): string {
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  if (value < 1024 * 1024 * 1024) return `${(value / 1024 / 1024).toFixed(1)} MB`;
  return `${(value / 1024 / 1024 / 1024).toFixed(1)} GB`;
}

function dateTime(value?: string): string {
  if (!value) return "—";
  const parsed = new Date(value);
  return Number.isNaN(parsed.getTime())
    ? value
    : new Intl.DateTimeFormat(undefined, {
        dateStyle: "medium",
        timeStyle: "short",
      }).format(parsed);
}

function scopeLabel(scope: BackupScope): string {
  const accountsLabel = scope.allAccounts
    ? t("settings.backupsV2.allAccounts")
    : t("settings.backupsV2.accountCount", { count: scope.accountIds?.length || 0 });
  const dates =
    scope.from || scope.to
      ? t("settings.backupsV2.dateRangeShort", {
          from: scope.from || "…",
          to: scope.to || "…",
        })
      : t("settings.backupsV2.allDates");
  const attachments = scope.includeAttachments
    ? t("settings.backupsV2.withAttachments")
    : t("settings.backupsV2.withoutAttachments");
  return `${accountsLabel} · ${dates} · ${attachments}`;
}

async function loadSchedule(): Promise<void> {
  loadingSchedule.value = true;
  try {
    const value = await api.get<BackupSchedule>("/api/v1/backups/schedule");
    applySchedule(value);
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    loadingSchedule.value = false;
  }
}

function applySchedule(value: BackupSchedule): void {
  schedule.enabled = value.enabled;
  schedule.frequency = value.frequency;
  schedule.runTime = value.runTime;
  schedule.weekday = value.weekday;
  schedule.dayOfMonth = value.dayOfMonth;
  schedule.timezone = value.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  schedule.from = value.scope.from || "";
  schedule.to = value.scope.to || "";
  schedule.allAccounts = value.scope.allAccounts;
  schedule.accountIds = [...(value.scope.accountIds || [])];
  schedule.includeAttachments = value.scope.includeAttachments;
  schedule.incremental = value.incremental;
  schedule.passphraseSet = value.passphraseSet;
  schedule.usePassphrase = value.passphraseSet;
  schedule.passphrase = "";
  schedule.nextRunAt = value.nextRunAt || "";
  schedule.lastRunAt = value.lastRunAt || "";
  schedule.lastError = value.lastError || "";
}

async function createBackup(): Promise<void> {
  if (!manual.allAccounts && selectedManualAccounts.value.length === 0) {
    addToast(t("settings.backupsV2.selectAccount"), "danger");
    return;
  }
  if (
    manual.usePassphrase &&
    manual.passphrase.length >= 8 &&
    manual.passphrase !== manual.confirmation
  ) {
    addToast(t("settings.backupsV2.passphraseMismatch"), "danger");
    return;
  }
  if (manual.usePassphrase && manual.passphrase.length < 8) {
    addToast(t("settings.backupsV2.passphraseTooShort"), "danger");
    return;
  }
  creating.value = true;
  try {
    const backup = await api.post<Backup>("/api/v1/backups", {
      from: manual.from,
      to: manual.to,
      accountIds: selectedManualAccounts.value,
      includeAttachments: manual.includeAttachments,
      incremental: manual.incremental,
      passphrase: manual.usePassphrase ? manual.passphrase : "",
    });
    manual.passphrase = "";
    manual.confirmation = "";
    manual.usePassphrase = false;
    await reloadSettings();
    addToast(t("settings.backups.toast.created", { filename: backup.filename }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    creating.value = false;
  }
}

async function saveSchedule(): Promise<void> {
  if (!schedule.allAccounts && schedule.accountIds.length === 0) {
    addToast(t("settings.backupsV2.selectAccount"), "danger");
    return;
  }
  if (schedule.usePassphrase && !schedule.passphraseSet && schedule.passphrase.length < 8) {
    addToast(t("settings.backupsV2.passphraseTooShort"), "danger");
    return;
  }
  if (
    schedule.usePassphrase &&
    schedule.passphrase &&
    schedule.passphrase.length < 8
  ) {
    addToast(t("settings.backupsV2.passphraseTooShort"), "danger");
    return;
  }
  savingSchedule.value = true;
  try {
    const input: BackupScheduleInput = {
      enabled: schedule.enabled,
      frequency: schedule.frequency,
      runTime: schedule.runTime,
      weekday: schedule.weekday,
      dayOfMonth: schedule.dayOfMonth,
      timezone: schedule.timezone,
      incremental: schedule.incremental,
      scope: {
        from: schedule.from,
        to: schedule.to,
        accountIds: schedule.allAccounts ? [] : schedule.accountIds,
        allAccounts: schedule.allAccounts,
        includeAttachments: schedule.includeAttachments,
      },
      passphrase: schedule.usePassphrase ? schedule.passphrase : "",
      clearPassphrase: !schedule.usePassphrase && schedule.passphraseSet,
    };
    const saved = await api.put<BackupSchedule>("/api/v1/backups/schedule", input);
    applySchedule(saved);
    addToast(t("settings.backupsV2.schedule.toast.saved"), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    savingSchedule.value = false;
  }
}

async function runScheduleNow(): Promise<void> {
  runningSchedule.value = true;
  try {
    const backup = await api.post<Backup>("/api/v1/backups/schedule/run");
    await Promise.all([reloadSettings(), loadSchedule()]);
    addToast(t("settings.backups.toast.created", { filename: backup.filename }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    runningSchedule.value = false;
  }
}

async function verifyBackup(backup: Backup): Promise<void> {
  verifying.value = backup.filename;
  try {
    await api.post(`/api/v1/backups/${encodeURIComponent(backup.filename)}/verify`);
    addToast(t("settings.backups.toast.verified"), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    verifying.value = "";
  }
}

function openDownload(backup: Backup): void {
  deleteCandidate.value = "";
  restoreCandidate.value = "";
  if (backup.protected) {
    downloadPassphrase.value = "";
    downloadCandidate.value = backup.filename;
    return;
  }
  void downloadBackup(backup, "");
}

async function downloadBackup(backup: Backup, passphrase: string): Promise<void> {
  downloading.value = backup.filename;
  try {
    await api.saveBackup(backup.filename, passphrase);
    downloadCandidate.value = "";
    downloadPassphrase.value = "";
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    downloading.value = "";
  }
}

function openRestore(backup: Backup): void {
  deleteCandidate.value = "";
  downloadCandidate.value = "";
  restoreCandidate.value = restoreCandidate.value === backup.filename ? "" : backup.filename;
  restorePassphrase.value = "";
}

function openDelete(backup: Backup): void {
  restoreCandidate.value = "";
  downloadCandidate.value = "";
  deleteCandidate.value = deleteCandidate.value === backup.filename ? "" : backup.filename;
}

async function restoreLocal(backup: Backup): Promise<void> {
  restoring.value = backup.filename;
  try {
    const result = await restoreBackup(backup.filename, restorePassphrase.value);
    if (!result) return;
    restoreCandidate.value = "";
    restorePassphrase.value = "";
    emit("changed");
    addToast(
      t("settings.backups.toast.restored", {
        filename: result.restored,
        safety: result.safetyBackup.filename,
      }),
      "success",
    );
  } finally {
    restoring.value = "";
  }
}

async function deleteBackup(backup: Backup): Promise<void> {
  deleting.value = backup.filename;
  try {
    await api.delete(`/api/v1/backups/${encodeURIComponent(backup.filename)}`);
    deleteCandidate.value = "";
    await reloadSettings();
    emit("changed");
    addToast(t("settings.backups.toast.deleted", { filename: backup.filename }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    deleting.value = "";
  }
}

function chooseUpload(event: Event): void {
  const target = event.target as HTMLInputElement;
  uploadFile.value = target.files?.[0] || null;
  uploadPassphrase.value = "";
}

async function restoreUpload(): Promise<void> {
  if (!uploadFile.value) return;
  uploading.value = true;
  try {
    const result = await restoreUploadedBackup(uploadFile.value, uploadPassphrase.value);
    if (!result) return;
    uploadFile.value = null;
    uploadPassphrase.value = "";
    emit("changed");
    addToast(
      t("settings.backups.toast.restored", {
        filename: result.restored,
        safety: result.safetyBackup.filename,
      }),
      "success",
    );
  } finally {
    uploading.value = false;
  }
}

onMounted(() => {
  void loadSchedule();
});
</script>

<template>
  <div class="backup-v2">
    <section class="settings-intro settings-intro--backup">
      <div>
        <p class="eyebrow">{{ t("settings.backupsV2.eyebrow") }}</p>
        <h2>{{ t("settings.backupsV2.title") }}</h2>
        <p>{{ t("settings.backupsV2.description") }}</p>
      </div>
      <div class="backup-v2__hero-actions">
        <span><ShieldCheck :size="15" /> {{ t("settings.backupsV2.portable") }}</span>
        <span><DatabaseBackup :size="15" /> {{ t("settings.backupsV2.incremental") }}</span>
      </div>
    </section>

    <div class="backup-v2__layout">
      <article class="backup-v2__panel">
        <header class="backup-v2__panel-header">
          <span class="backup-v2__icon"><DatabaseBackup :size="20" /></span>
          <div>
            <p class="eyebrow">{{ t("settings.backupsV2.manual.eyebrow") }}</p>
            <h3>{{ t("settings.backupsV2.manual.title") }}</h3>
          </div>
        </header>
        <div class="backup-v2__date-grid">
          <label>
            <span>{{ t("settings.backupsV2.from") }}</span>
            <input v-model="manual.from" type="date" />
          </label>
          <label>
            <span>{{ t("settings.backupsV2.to") }}</span>
            <input v-model="manual.to" type="date" />
          </label>
        </div>
        <label class="backup-v2__check backup-v2__check--strong">
          <input v-model="manual.allAccounts" type="checkbox" />
          <span>
            <strong>{{ t("settings.backupsV2.allAccounts") }}</strong>
            <small>{{ t("settings.backupsV2.allAccountsHint") }}</small>
          </span>
        </label>
        <div v-if="!manual.allAccounts" class="backup-v2__account-list">
          <label v-for="account in accounts" :key="account.id">
            <input v-model="manual.accountIds" type="checkbox" :value="account.id" />
            <span><strong>{{ account.name }}</strong><small>{{ account.email }}</small></span>
          </label>
        </div>
        <div class="backup-v2__checks">
          <label class="backup-v2__check">
            <input v-model="manual.includeAttachments" type="checkbox" />
            <span>
              <strong>{{ t("settings.backupsV2.includeAttachments") }}</strong>
              <small>{{ t("settings.backupsV2.includeAttachmentsHint") }}</small>
            </span>
          </label>
          <label class="backup-v2__check">
            <input v-model="manual.incremental" type="checkbox" />
            <span>
              <strong>{{ t("settings.backupsV2.incremental") }}</strong>
              <small>{{ t("settings.backupsV2.incrementalHint") }}</small>
            </span>
          </label>
        </div>
        <label class="backup-v2__check">
          <input v-model="manual.usePassphrase" type="checkbox" />
          <span>
            <strong>{{ t("settings.backupsV2.usePassphrase") }}</strong>
            <small>{{ t("settings.backupsV2.usePassphraseHint") }}</small>
          </span>
        </label>
        <div v-if="manual.usePassphrase" class="backup-v2__secret-grid">
          <label>
            <span>{{ t("settings.backupsV2.passphrase") }}</span>
            <input
              v-model="manual.passphrase"
              type="password"
              autocomplete="new-password"
              minlength="8"
            />
          </label>
          <label>
            <span>{{ t("settings.backupsV2.confirmPassphrase") }}</span>
            <input
              v-model="manual.confirmation"
              type="password"
              autocomplete="new-password"
              minlength="8"
            />
          </label>
        </div>
        <div class="backup-v2__panel-footer">
          <p><LockKeyhole :size="14" /> {{ t("settings.backupsV2.manual.note") }}</p>
          <button class="button button--primary" type="button" :disabled="creating" @click="createBackup">
            <LoaderCircle v-if="creating" :size="16" class="spinning" />
            <DatabaseBackup v-else :size="16" />
            {{ creating ? t("settings.backups.creating") : t("settings.backupsV2.manual.create") }}
          </button>
        </div>
      </article>

      <article class="backup-v2__panel">
        <header class="backup-v2__panel-header">
          <span class="backup-v2__icon backup-v2__icon--schedule"><CalendarClock :size="20" /></span>
          <div>
            <p class="eyebrow">{{ t("settings.backupsV2.schedule.eyebrow") }}</p>
            <h3>{{ t("settings.backupsV2.schedule.title") }}</h3>
          </div>
          <span v-if="schedule.nextRunAt" class="backup-v2__next">
            <Clock3 :size="13" /> {{ t("settings.backupsV2.schedule.next", { time: dateTime(schedule.nextRunAt) }) }}
          </span>
        </header>
        <div v-if="loadingSchedule" class="backup-v2__loading">
          <LoaderCircle :size="18" class="spinning" /> {{ t("settings.backupsV2.schedule.loading") }}
        </div>
        <template v-else>
          <label class="backup-v2__switch">
            <span>
              <strong>{{ t("settings.backupsV2.schedule.enabled") }}</strong>
              <small>{{ t("settings.backupsV2.schedule.enabledHint") }}</small>
            </span>
            <input v-model="schedule.enabled" type="checkbox" />
          </label>
          <div class="backup-v2__schedule-grid">
            <label>
              <span>{{ t("settings.backupsV2.schedule.frequency") }}</span>
              <select v-model="schedule.frequency">
                <option value="daily">{{ t("settings.backupsV2.schedule.daily") }}</option>
                <option value="weekly">{{ t("settings.backupsV2.schedule.weekly") }}</option>
                <option value="monthly">{{ t("settings.backupsV2.schedule.monthly") }}</option>
              </select>
            </label>
            <label v-if="schedule.frequency === 'weekly'">
              <span>{{ t("settings.backupsV2.schedule.weekday") }}</span>
              <select v-model.number="schedule.weekday">
                <option v-for="day in weekdayOptions" :key="day.value" :value="day.value">
                  {{ t(`settings.backupsV2.weekdays.${day.key}`) }}
                </option>
              </select>
            </label>
            <label v-if="schedule.frequency === 'monthly'">
              <span>{{ t("settings.backupsV2.schedule.dayOfMonth") }}</span>
              <input v-model.number="schedule.dayOfMonth" type="number" min="1" max="28" />
            </label>
            <label>
              <span>{{ t("settings.backupsV2.schedule.time") }}</span>
              <input v-model="schedule.runTime" type="time" />
            </label>
            <label>
              <span>{{ t("settings.backupsV2.schedule.timezone") }}</span>
              <input v-model.trim="schedule.timezone" type="text" />
            </label>
          </div>
          <div class="backup-v2__date-grid">
            <label>
              <span>{{ t("settings.backupsV2.fromOptional") }}</span>
              <input v-model="schedule.from" type="date" />
            </label>
            <label>
              <span>{{ t("settings.backupsV2.toOptional") }}</span>
              <input v-model="schedule.to" type="date" />
            </label>
          </div>
          <label class="backup-v2__check backup-v2__check--strong">
            <input v-model="schedule.allAccounts" type="checkbox" />
            <span><strong>{{ t("settings.backupsV2.allAccounts") }}</strong></span>
          </label>
          <div v-if="!schedule.allAccounts" class="backup-v2__account-list">
            <label v-for="account in accounts" :key="account.id">
              <input v-model="schedule.accountIds" type="checkbox" :value="account.id" />
              <span><strong>{{ account.name }}</strong><small>{{ account.email }}</small></span>
            </label>
          </div>
          <div class="backup-v2__checks">
            <label class="backup-v2__check">
              <input v-model="schedule.includeAttachments" type="checkbox" />
              <span><strong>{{ t("settings.backupsV2.includeAttachments") }}</strong></span>
            </label>
            <label class="backup-v2__check">
              <input v-model="schedule.incremental" type="checkbox" />
              <span><strong>{{ t("settings.backupsV2.incremental") }}</strong></span>
            </label>
          </div>
          <label class="backup-v2__check">
            <input v-model="schedule.usePassphrase" type="checkbox" />
            <span>
              <strong>{{ t("settings.backupsV2.usePassphrase") }}</strong>
              <small v-if="schedule.passphraseSet && schedule.usePassphrase">
                {{ t("settings.backupsV2.schedule.keySaved") }}
              </small>
            </span>
          </label>
          <div v-if="schedule.usePassphrase" class="backup-v2__secret-grid backup-v2__secret-grid--single">
            <label>
              <span>{{ t("settings.backupsV2.passphrase") }}</span>
              <input
                v-model="schedule.passphrase"
                type="password"
                autocomplete="new-password"
                :placeholder="schedule.passphraseSet ? t('settings.backupsV2.schedule.keepKey') : ''"
              />
            </label>
          </div>
          <div v-if="schedule.lastError" class="backup-v2__warning">
            <strong>{{ t("settings.backupsV2.schedule.lastError") }}</strong>
            <span>{{ schedule.lastError }}</span>
          </div>
          <div class="backup-v2__panel-footer">
            <p>
              <Clock3 :size="14" />
              {{ schedule.lastRunAt ? t("settings.backupsV2.schedule.last", { time: dateTime(schedule.lastRunAt) }) : t("settings.backupsV2.schedule.never") }}
            </p>
            <div class="backup-v2__actions">
              <button class="button button--ghost button--compact" type="button" :disabled="runningSchedule" @click="runScheduleNow">
                <LoaderCircle v-if="runningSchedule" :size="14" class="spinning" />
                <Play v-else :size="14" />
                {{ t("settings.backupsV2.schedule.runNow") }}
              </button>
              <button class="button button--soft button--compact" type="button" :disabled="savingSchedule" @click="saveSchedule">
                <LoaderCircle v-if="savingSchedule" :size="14" class="spinning" />
                <CheckCircle2 v-else :size="14" />
                {{ t("settings.backupsV2.schedule.save") }}
              </button>
            </div>
          </div>
        </template>
      </article>
    </div>

    <section class="backup-v2__upload">
      <div>
        <span class="backup-v2__upload-icon"><Upload :size="20" /></span>
        <div>
          <p class="eyebrow">{{ t("settings.backupsV2.upload.eyebrow") }}</p>
          <h3>{{ t("settings.backupsV2.upload.title") }}</h3>
          <p>{{ t("settings.backupsV2.upload.description") }}</p>
        </div>
      </div>
      <div class="backup-v2__upload-controls">
        <label class="backup-v2__file">
          <FileArchive :size="17" />
          <span>{{ uploadFile?.name || t("settings.backupsV2.upload.choose") }}</span>
          <input type="file" accept=".omxb,application/octet-stream" @change="chooseUpload" />
        </label>
        <label>
          <span>{{ t("settings.backupsV2.passphraseOptional") }}</span>
          <input v-model="uploadPassphrase" type="password" autocomplete="off" />
        </label>
        <button
          class="button button--danger-quiet"
          type="button"
          :disabled="!uploadFile || uploading"
          @click="restoreUpload"
        >
          <LoaderCircle v-if="uploading" :size="16" class="spinning" />
          <ArchiveRestore v-else :size="16" />
          {{ uploading ? t("settings.backupsV2.upload.restoring") : t("settings.backupsV2.upload.restore") }}
        </button>
      </div>
      <p class="backup-v2__upload-note"><ShieldCheck :size="14" /> {{ t("settings.backupsV2.upload.safety") }}</p>
    </section>

    <section class="backup-v2__history">
      <header>
        <div>
          <p class="eyebrow">{{ t("settings.backupsV2.history.eyebrow") }}</p>
          <h3>{{ t("settings.backupsV2.history.title") }}</h3>
        </div>
        <span>{{ t("settings.backupsV2.history.count", { count: backups.length }) }}</span>
      </header>
      <div v-if="!backups.length" class="backup-v2__empty">
        <DatabaseBackup :size="24" />
        <strong>{{ t("settings.backups.emptyTitle") }}</strong>
        <p>{{ t("settings.backupsV2.history.empty") }}</p>
      </div>
      <div v-else class="backup-v2__cards">
        <article v-for="backup in backups" :key="backup.filename" class="backup-v2__backup-card">
          <header>
            <span class="backup-v2__file-icon"><FileArchive :size="20" /></span>
            <div>
              <strong>{{ backup.filename }}</strong>
              <small>{{ dateTime(backup.createdAt) }} · {{ fileSize(backup.size) }}</small>
            </div>
            <span v-if="backup.verified" class="backup-v2__badge backup-v2__badge--ok">
              <CheckCircle2 :size="12" /> {{ t("settings.backups.verified") }}
            </span>
          </header>
          <div class="backup-v2__tags">
            <span>{{ backup.full ? t("settings.backupsV2.tag.full") : t("settings.backupsV2.tag.scoped") }}</span>
            <span v-if="backup.incremental">{{ t("settings.backupsV2.tag.incremental") }}</span>
            <span v-if="backup.protected" class="backup-v2__badge backup-v2__badge--key"><KeyRound :size="11" /> {{ t("settings.backupsV2.tag.key") }}</span>
          </div>
          <p class="backup-v2__scope">{{ scopeLabel(backup.scope) }}</p>
          <dl>
            <div><dt>{{ t("settings.backupsV2.messages") }}</dt><dd>{{ backup.contents.messages }}</dd></div>
            <div><dt>{{ t("settings.backupsV2.attachments") }}</dt><dd>{{ backup.contents.attachments }}</dd></div>
            <div v-if="backup.savedBytes"><dt>{{ t("settings.backupsV2.saved") }}</dt><dd>{{ fileSize(backup.savedBytes) }}</dd></div>
          </dl>
          <footer>
            <button class="button button--ghost button--compact" type="button" :disabled="verifying === backup.filename" @click="verifyBackup(backup)">
              <RefreshCw :size="14" :class="{ spinning: verifying === backup.filename }" />
              {{ t("settings.backups.verify") }}
            </button>
            <button class="button button--soft button--compact" type="button" :disabled="downloading === backup.filename" @click="openDownload(backup)">
              <LoaderCircle v-if="downloading === backup.filename" :size="14" class="spinning" />
              <Download v-else :size="14" />
              {{ t("settings.backups.download") }}
            </button>
            <button class="button button--danger-quiet button--compact" type="button" @click="openRestore(backup)">
              <ArchiveRestore :size="14" /> {{ t("settings.backups.restore") }}
            </button>
            <button class="button button--ghost button--compact" type="button" @click="openDelete(backup)">
              <Trash2 :size="14" /> {{ t("settings.backups.delete") }}
            </button>
          </footer>
          <div v-if="downloadCandidate === backup.filename" class="backup-v2__inline-confirm">
            <div>
              <strong>{{ t("settings.backupsV2.downloadProtected") }}</strong>
              <input v-model="downloadPassphrase" type="password" autocomplete="off" :placeholder="t('settings.backupsV2.passphrase')" />
            </div>
            <button class="button button--ghost button--compact" type="button" @click="downloadCandidate = ''">{{ t("actions.cancel") }}</button>
            <button class="button button--primary button--compact" type="button" :disabled="!downloadPassphrase" @click="downloadBackup(backup, downloadPassphrase)">
              <Download :size="14" /> {{ t("settings.backups.download") }}
            </button>
          </div>
          <div v-if="restoreCandidate === backup.filename" class="backup-v2__inline-confirm backup-v2__inline-confirm--danger">
            <div>
              <strong>{{ t("settings.backups.restoreConfirmTitle") }}</strong>
              <p>{{ backup.full ? t("settings.backupsV2.restoreFullHint") : t("settings.backupsV2.restoreScopedHint") }}</p>
              <input v-if="backup.protected" v-model="restorePassphrase" type="password" autocomplete="off" :placeholder="t('settings.backupsV2.passphrase')" />
            </div>
            <button class="button button--ghost button--compact" type="button" @click="restoreCandidate = ''">{{ t("actions.cancel") }}</button>
            <button class="button button--danger-quiet button--compact" type="button" :disabled="restoring === backup.filename || (backup.protected && !restorePassphrase)" @click="restoreLocal(backup)">
              <LoaderCircle v-if="restoring === backup.filename" :size="14" class="spinning" />
              <ArchiveRestore v-else :size="14" />
              {{ t("settings.backups.confirmRestore") }}
            </button>
          </div>
          <div v-if="deleteCandidate === backup.filename" class="backup-v2__inline-confirm">
            <div>
              <strong>{{ t("settings.backups.deleteConfirmTitle") }}</strong>
              <p>{{ t("settings.backups.deleteConfirmBody") }}</p>
            </div>
            <button class="button button--ghost button--compact" type="button" @click="deleteCandidate = ''">{{ t("actions.cancel") }}</button>
            <button class="button button--danger-quiet button--compact" type="button" :disabled="deleting === backup.filename" @click="deleteBackup(backup)">
              <LoaderCircle v-if="deleting === backup.filename" :size="14" class="spinning" />
              <Trash2 v-else :size="14" />
              {{ t("settings.backups.confirmDelete") }}
            </button>
          </div>
        </article>
      </div>
    </section>
  </div>
</template>

<style scoped>
.backup-v2 {
  display: grid;
  gap: 18px;
  padding-bottom: 32px;
  container-type: inline-size;
}

.backup-v2__hero-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 8px;
}

.backup-v2__hero-actions span,
.backup-v2__next {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 7px 10px;
  border: 1px solid var(--border-subtle);
  border-radius: 999px;
  background: var(--surface-raised);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 650;
}

.backup-v2__layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 16px;
}

.backup-v2__panel,
.backup-v2__upload,
.backup-v2__history {
  border: 1px solid var(--border-subtle);
  border-radius: 20px;
  background: var(--surface-raised);
  box-shadow: var(--shadow-sm);
}

.backup-v2__panel {
  display: grid;
  align-content: start;
  gap: 14px;
  padding: 20px;
}

.backup-v2__panel-header {
  display: flex;
  align-items: center;
  gap: 12px;
}

.backup-v2__panel-header > div {
  min-width: 0;
  flex: 1;
}

.backup-v2__panel-header h3,
.backup-v2__upload h3,
.backup-v2__history h3 {
  margin: 2px 0 0;
  font-size: 18px;
  letter-spacing: -0.02em;
}

.backup-v2__icon,
.backup-v2__upload-icon,
.backup-v2__file-icon {
  display: inline-flex;
  width: 40px;
  height: 40px;
  flex: 0 0 40px;
  align-items: center;
  justify-content: center;
  border-radius: 13px;
  background: color-mix(in srgb, var(--accent) 13%, transparent);
  color: var(--accent);
}

.backup-v2__icon--schedule {
  background: color-mix(in srgb, #a86b00 14%, transparent);
  color: #a86b00;
}

.backup-v2__date-grid,
.backup-v2__secret-grid,
.backup-v2__schedule-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.backup-v2__secret-grid--single {
  grid-template-columns: 1fr;
}

.backup-v2__panel label > span,
.backup-v2__upload-controls label > span {
  display: block;
  margin-bottom: 5px;
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.04em;
  text-transform: uppercase;
}

.backup-v2 input[type="date"],
.backup-v2 input[type="time"],
.backup-v2 input[type="number"],
.backup-v2 input[type="text"],
.backup-v2 input[type="password"],
.backup-v2 select {
  width: 100%;
  min-height: 38px;
  padding: 8px 10px;
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  background: var(--surface-base);
  color: var(--text-primary);
  outline: none;
}

.backup-v2 input:focus,
.backup-v2 select:focus {
  border-color: var(--accent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 14%, transparent);
}

.backup-v2__check {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 10px 11px;
  border: 1px solid var(--border-subtle);
  border-radius: 12px;
  background: color-mix(in srgb, var(--surface-base) 72%, transparent);
  cursor: pointer;
}

.backup-v2__check input,
.backup-v2__account-list input {
  margin-top: 2px;
  accent-color: var(--accent);
}

.backup-v2__check span {
  display: grid;
  gap: 2px;
}

.backup-v2__check strong {
  font-size: 13px;
}

.backup-v2__check small {
  color: var(--text-tertiary);
  font-size: 11px;
  line-height: 1.4;
}

.backup-v2__checks {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.backup-v2__account-list {
  display: grid;
  max-height: 170px;
  gap: 6px;
  overflow: auto;
  padding: 4px;
  border: 1px solid var(--border-subtle);
  border-radius: 12px;
  background: var(--surface-base);
}

.backup-v2__account-list label {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 7px 9px;
  border-radius: 8px;
  cursor: pointer;
}

.backup-v2__account-list label:hover {
  background: var(--surface-hover);
}

.backup-v2__account-list span {
  display: grid;
  gap: 1px;
}

.backup-v2__account-list small {
  color: var(--text-tertiary);
  font-size: 11px;
}

.backup-v2__panel-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 4px;
}

.backup-v2__panel-footer > p {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  color: var(--text-tertiary);
  font-size: 11px;
}

.backup-v2__actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 7px;
}

.backup-v2 button {
  flex: 0 0 auto;
  white-space: nowrap;
}

.backup-v2__switch {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 13px;
  border: 1px solid color-mix(in srgb, var(--accent) 25%, var(--border-subtle));
  border-radius: 13px;
  background: color-mix(in srgb, var(--accent) 6%, var(--surface-base));
}

.backup-v2__switch span {
  display: grid;
  gap: 2px;
}

.backup-v2__switch small {
  color: var(--text-tertiary);
}

.backup-v2__switch input {
  width: 38px;
  height: 21px;
  accent-color: var(--accent);
}

.backup-v2__loading {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 26px;
  color: var(--text-tertiary);
}

.backup-v2__warning {
  display: grid;
  gap: 3px;
  padding: 10px 12px;
  border: 1px solid color-mix(in srgb, var(--danger) 35%, transparent);
  border-radius: 11px;
  background: color-mix(in srgb, var(--danger) 8%, transparent);
  color: var(--danger);
  font-size: 12px;
}

.backup-v2__upload {
  display: grid;
  gap: 16px;
  padding: 20px;
  border-style: dashed;
}

.backup-v2__upload > div:first-child {
  display: flex;
  align-items: flex-start;
  gap: 13px;
}

.backup-v2__upload p {
  margin: 4px 0 0;
  color: var(--text-secondary);
  font-size: 13px;
  line-height: 1.45;
}

.backup-v2__upload-controls {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(180px, 0.8fr) auto;
  align-items: end;
  gap: 10px;
}

.backup-v2__file {
  display: flex;
  min-height: 38px;
  align-items: center;
  gap: 8px;
  padding: 8px 11px;
  overflow: hidden;
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  background: var(--surface-base);
  cursor: pointer;
}

.backup-v2__file span {
  overflow: hidden;
  margin: 0 !important;
  color: var(--text-primary) !important;
  font-size: 13px !important;
  letter-spacing: 0 !important;
  text-overflow: ellipsis;
  text-transform: none !important;
  white-space: nowrap;
}

.backup-v2__file input {
  display: none;
}

.backup-v2__upload-note {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0 !important;
  color: var(--text-tertiary) !important;
  font-size: 11px !important;
}

.backup-v2__history {
  padding: 20px;
}

.backup-v2__history > header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 14px;
}

.backup-v2__history > header > span {
  color: var(--text-tertiary);
  font-size: 12px;
}

.backup-v2__empty {
  display: grid;
  justify-items: center;
  gap: 6px;
  padding: 38px 20px;
  color: var(--text-tertiary);
  text-align: center;
}

.backup-v2__empty strong {
  color: var(--text-primary);
}

.backup-v2__empty p {
  max-width: 460px;
  margin: 0;
  font-size: 12px;
}

.backup-v2__cards {
  display: grid;
  gap: 11px;
}

.backup-v2__backup-card {
  display: grid;
  gap: 10px;
  padding: 14px;
  border: 1px solid var(--border-subtle);
  border-radius: 16px;
  background: var(--surface-base);
}

.backup-v2__backup-card > header {
  display: flex;
  align-items: center;
  gap: 11px;
}

.backup-v2__backup-card > header > div {
  display: grid;
  min-width: 0;
  flex: 1;
  gap: 2px;
}

.backup-v2__backup-card > header strong {
  overflow: hidden;
  font-size: 13px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.backup-v2__backup-card > header small {
  color: var(--text-tertiary);
}

.backup-v2__file-icon {
  width: 36px;
  height: 36px;
  flex-basis: 36px;
  border-radius: 11px;
}

.backup-v2__badge,
.backup-v2__tags > span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 7px;
  border-radius: 999px;
  background: var(--surface-hover);
  color: var(--text-secondary);
  font-size: 10px;
  font-weight: 750;
  letter-spacing: 0.03em;
  text-transform: uppercase;
}

.backup-v2__badge--ok {
  background: color-mix(in srgb, #18875a 13%, transparent);
  color: #18875a;
}

.backup-v2__badge--key {
  background: color-mix(in srgb, var(--accent) 12%, transparent);
  color: var(--accent);
}

.backup-v2__tags {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.backup-v2__scope {
  margin: 0;
  color: var(--text-secondary);
  font-size: 12px;
}

.backup-v2__backup-card dl {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin: 0;
}

.backup-v2__backup-card dl div {
  display: flex;
  align-items: baseline;
  gap: 5px;
  padding: 5px 8px;
  border-radius: 8px;
  background: var(--surface-raised);
}

.backup-v2__backup-card dt {
  color: var(--text-tertiary);
  font-size: 10px;
  text-transform: uppercase;
}

.backup-v2__backup-card dd {
  margin: 0;
  font-size: 12px;
  font-weight: 700;
}

.backup-v2__backup-card footer {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.backup-v2__inline-confirm {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  padding: 11px;
  border: 1px solid color-mix(in srgb, var(--accent) 28%, var(--border-subtle));
  border-radius: 12px;
  background: color-mix(in srgb, var(--accent) 5%, var(--surface-raised));
}

.backup-v2__inline-confirm--danger {
  border-color: color-mix(in srgb, var(--danger) 28%, var(--border-subtle));
  background: color-mix(in srgb, var(--danger) 5%, var(--surface-raised));
}

.backup-v2__inline-confirm > div {
  display: grid;
  flex: 1;
  gap: 5px;
}

.backup-v2__inline-confirm p {
  margin: 0;
  color: var(--text-tertiary);
  font-size: 11px;
}

.backup-v2__inline-confirm input {
  max-width: 320px;
}

@media (max-width: 1050px) {
  .backup-v2__layout {
    grid-template-columns: 1fr;
  }
}

@container (max-width: 860px) {
  .backup-v2__layout {
    grid-template-columns: 1fr;
  }
}

@container (max-width: 620px) {
  .backup-v2__date-grid,
  .backup-v2__secret-grid,
  .backup-v2__schedule-grid,
  .backup-v2__checks,
  .backup-v2__upload-controls {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 760px) {
  .backup-v2__date-grid,
  .backup-v2__secret-grid,
  .backup-v2__schedule-grid,
  .backup-v2__checks,
  .backup-v2__upload-controls {
    grid-template-columns: 1fr;
  }

  .backup-v2__panel-footer,
  .backup-v2__inline-confirm {
    align-items: stretch;
    flex-direction: column;
  }

  .backup-v2__panel-header {
    align-items: flex-start;
    flex-wrap: wrap;
  }
}
</style>
