<script setup lang="ts">
import { computed, onMounted, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArchiveRestore,
  CalendarClock,
  CheckCircle2,
  ChevronDown,
  Clock3,
  Copy,
  DatabaseBackup,
  Download,
  FileArchive,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  Play,
  RefreshCw,
  ShieldCheck,
  Sparkles,
  Trash2,
  Upload,
} from "lucide-vue-next";
import { api, copyText } from "../api";
import { formatBackupKeyRecord, generateBackupKey } from "../backupKey";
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
  allTime: true,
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
  from: "",
  to: "",
  allTime: true,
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
const generatedScheduleKey = ref("");

const accounts = computed(() => state.accounts);
const backups = computed(() => state.backups);
const selectedManualAccounts = computed(() =>
  manual.allAccounts ? [] : manual.accountIds.filter((id) => accounts.value.some((account) => account.id === id)),
);
const generatedKeyVisible = computed(
  () => generatedScheduleKey.value !== "" && schedule.passphrase === generatedScheduleKey.value,
);

function currentTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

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
  schedule.from = value.scope.from || "";
  schedule.to = value.scope.to || "";
  schedule.allTime = !schedule.from && !schedule.to;
  schedule.allAccounts = value.scope.allAccounts;
  schedule.accountIds = [...(value.scope.accountIds || [])];
  schedule.includeAttachments = value.scope.includeAttachments;
  schedule.incremental = value.incremental;
  schedule.passphraseSet = value.passphraseSet;
  schedule.usePassphrase = value.passphraseSet;
  schedule.passphrase = "";
  generatedScheduleKey.value = "";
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
      from: manual.allTime ? "" : manual.from,
      to: manual.allTime ? "" : manual.to,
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
      timezone: currentTimezone(),
      incremental: schedule.incremental,
      scope: {
        from: schedule.allTime ? "" : schedule.from,
        to: schedule.allTime ? "" : schedule.to,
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

function generateScheduleKey(): void {
  const key = generateBackupKey();
  schedule.usePassphrase = true;
  schedule.passphrase = key;
  generatedScheduleKey.value = key;
  addToast(t("settings.backupsV2.key.generated"), "success");
}

async function copyGeneratedKey(): Promise<void> {
  if (!generatedScheduleKey.value) return;
  try {
    await copyText(generatedScheduleKey.value);
    addToast(t("settings.backupsV2.key.copied"), "success");
  } catch {
    addToast(t("settings.backupsV2.key.copyFailed"), "danger");
  }
}

async function downloadGeneratedKey(): Promise<void> {
  if (!generatedScheduleKey.value) return;
  try {
    const content = formatBackupKeyRecord({
      contentLabel: t("settings.backupsV2.keyFile.contentLabel"),
      content: t("settings.backupsV2.keyFile.content"),
      urlLabel: t("settings.backupsV2.keyFile.urlLabel"),
      url: api.baseUrl(),
      keyLabel: t("settings.backupsV2.keyFile.keyLabel"),
      key: generatedScheduleKey.value,
    });
    const saved = await api.saveBlob(
      "openmailx-backup-key.txt",
      new Blob([content], { type: "text/plain;charset=utf-8" }),
    );
    if (!saved) return;
    addToast(t("settings.backupsV2.key.downloaded"), "success");
  } catch {
    addToast(t("settings.backupsV2.key.downloadFailed"), "danger");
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
      <details class="backup-v2__panel">
        <summary class="backup-v2__panel-header">
          <span class="backup-v2__icon"><DatabaseBackup :size="20" /></span>
          <div class="backup-v2__summary-copy">
            <p class="eyebrow">{{ t("settings.backupsV2.manual.eyebrow") }}</p>
            <h3>{{ t("settings.backupsV2.manual.title") }}</h3>
          </div>
          <ChevronDown class="backup-v2__chevron" :size="18" aria-hidden="true" />
        </summary>
        <div class="backup-v2__panel-body">
        <label class="backup-v2__switch">
          <span>
            <strong>{{ t("settings.backupsV2.allTime") }}</strong>
            <small>{{ t("settings.backupsV2.allTimeHint") }}</small>
          </span>
          <input v-model="manual.allTime" type="checkbox" />
          <i aria-hidden="true"></i>
        </label>
        <Transition name="backup-reveal">
          <div v-if="!manual.allTime" class="backup-v2__date-grid">
            <label>
              <span>{{ t("settings.backupsV2.from") }}</span>
              <input v-model="manual.from" type="date" />
            </label>
            <label>
              <span>{{ t("settings.backupsV2.to") }}</span>
              <input v-model="manual.to" type="date" />
            </label>
          </div>
        </Transition>
        <label class="backup-v2__switch">
          <span>
            <strong>{{ t("settings.backupsV2.allAccounts") }}</strong>
            <small>{{ t("settings.backupsV2.allAccountsHint") }}</small>
          </span>
          <input v-model="manual.allAccounts" type="checkbox" />
          <i aria-hidden="true"></i>
        </label>
        <div v-if="!manual.allAccounts" class="backup-v2__account-list">
          <label v-for="account in accounts" :key="account.id" class="backup-v2__switch">
            <span>
              <strong>{{ account.name }}</strong>
              <small>{{ account.email }}</small>
            </span>
            <input v-model="manual.accountIds" type="checkbox" :value="account.id" />
            <i aria-hidden="true"></i>
          </label>
        </div>
        <div class="backup-v2__checks">
          <label class="backup-v2__switch">
            <span>
              <strong>{{ t("settings.backupsV2.includeAttachments") }}</strong>
              <small>{{ t("settings.backupsV2.includeAttachmentsHint") }}</small>
            </span>
            <input v-model="manual.includeAttachments" type="checkbox" />
            <i aria-hidden="true"></i>
          </label>
          <label class="backup-v2__switch">
            <span>
              <strong>{{ t("settings.backupsV2.incremental") }}</strong>
              <small>{{ t("settings.backupsV2.incrementalHint") }}</small>
            </span>
            <input v-model="manual.incremental" type="checkbox" />
            <i aria-hidden="true"></i>
          </label>
        </div>
        <label class="backup-v2__switch">
          <span>
            <strong>{{ t("settings.backupsV2.usePassphrase") }}</strong>
            <small>{{ t("settings.backupsV2.usePassphraseHint") }}</small>
          </span>
          <input v-model="manual.usePassphrase" type="checkbox" />
          <i aria-hidden="true"></i>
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
        </div>
      </details>

      <details class="backup-v2__panel">
        <summary class="backup-v2__panel-header">
          <span class="backup-v2__icon backup-v2__icon--schedule"><CalendarClock :size="20" /></span>
          <div class="backup-v2__summary-copy">
            <p class="eyebrow">{{ t("settings.backupsV2.schedule.eyebrow") }}</p>
            <h3>{{ t("settings.backupsV2.schedule.title") }}</h3>
          </div>
          <span v-if="schedule.nextRunAt" class="backup-v2__next">
            <Clock3 :size="13" /> {{ t("settings.backupsV2.schedule.next", { time: dateTime(schedule.nextRunAt) }) }}
          </span>
          <ChevronDown class="backup-v2__chevron" :size="18" aria-hidden="true" />
        </summary>
        <div class="backup-v2__panel-body">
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
            <i aria-hidden="true"></i>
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
          </div>
          <label class="backup-v2__switch">
            <span>
              <strong>{{ t("settings.backupsV2.allTime") }}</strong>
              <small>{{ t("settings.backupsV2.allTimeHint") }}</small>
            </span>
            <input v-model="schedule.allTime" type="checkbox" />
            <i aria-hidden="true"></i>
          </label>
          <Transition name="backup-reveal">
            <div v-if="!schedule.allTime" class="backup-v2__date-grid">
              <label>
                <span>{{ t("settings.backupsV2.fromOptional") }}</span>
                <input v-model="schedule.from" type="date" />
              </label>
              <label>
                <span>{{ t("settings.backupsV2.toOptional") }}</span>
                <input v-model="schedule.to" type="date" />
              </label>
            </div>
          </Transition>
          <label class="backup-v2__switch">
            <span>
              <strong>{{ t("settings.backupsV2.allAccounts") }}</strong>
              <small>{{ t("settings.backupsV2.allAccountsHint") }}</small>
            </span>
            <input v-model="schedule.allAccounts" type="checkbox" />
            <i aria-hidden="true"></i>
          </label>
          <div v-if="!schedule.allAccounts" class="backup-v2__account-list">
            <label v-for="account in accounts" :key="account.id" class="backup-v2__switch">
              <span>
                <strong>{{ account.name }}</strong>
                <small>{{ account.email }}</small>
              </span>
              <input v-model="schedule.accountIds" type="checkbox" :value="account.id" />
              <i aria-hidden="true"></i>
            </label>
          </div>
          <div class="backup-v2__checks">
            <label class="backup-v2__switch">
              <span>
                <strong>{{ t("settings.backupsV2.includeAttachments") }}</strong>
                <small>{{ t("settings.backupsV2.includeAttachmentsHint") }}</small>
              </span>
              <input v-model="schedule.includeAttachments" type="checkbox" />
              <i aria-hidden="true"></i>
            </label>
            <label class="backup-v2__switch">
              <span>
                <strong>{{ t("settings.backupsV2.incremental") }}</strong>
                <small>{{ t("settings.backupsV2.incrementalHint") }}</small>
              </span>
              <input v-model="schedule.incremental" type="checkbox" />
              <i aria-hidden="true"></i>
            </label>
          </div>
          <label class="backup-v2__switch">
            <span>
              <strong>{{ t("settings.backupsV2.usePassphrase") }}</strong>
              <small v-if="schedule.passphraseSet && schedule.usePassphrase">
                {{ t("settings.backupsV2.schedule.keySaved") }}
              </small>
            </span>
            <input v-model="schedule.usePassphrase" type="checkbox" />
            <i aria-hidden="true"></i>
          </label>
          <div v-if="schedule.usePassphrase" class="backup-v2__secret-grid backup-v2__secret-grid--single">
            <label>
              <span>{{ t("settings.backupsV2.passphrase") }}</span>
              <div class="backup-v2__key-input">
                <input
                  v-model="schedule.passphrase"
                  type="password"
                  autocomplete="new-password"
                  :placeholder="schedule.passphraseSet ? t('settings.backupsV2.schedule.keepKey') : ''"
                />
                <button class="button button--soft button--compact" type="button" @click="generateScheduleKey">
                  <Sparkles :size="14" />
                  {{ t("settings.backupsV2.generateKey") }}
                </button>
              </div>
            </label>
          </div>
          <div v-if="generatedKeyVisible" class="backup-v2__generated-key">
            <span>{{ t("settings.backupsV2.key.generatedLabel") }}</span>
            <code>{{ generatedScheduleKey }}</code>
            <p>{{ t("settings.backupsV2.key.oneTimeHint") }}</p>
            <div class="backup-v2__generated-key-actions">
              <button class="button button--soft button--compact" type="button" @click="copyGeneratedKey">
                <Copy :size="14" />
                {{ t("actions.copy") }}
              </button>
              <button class="button button--ghost button--compact" type="button" @click="downloadGeneratedKey">
                <Download :size="14" />
                {{ t("settings.backupsV2.key.download") }}
              </button>
            </div>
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
        </div>
      </details>
    </div>

    <details class="backup-v2__upload">
      <summary class="backup-v2__panel-header">
        <span class="backup-v2__upload-icon"><Upload :size="20" /></span>
        <div class="backup-v2__summary-copy">
          <p class="eyebrow">{{ t("settings.backupsV2.upload.eyebrow") }}</p>
          <h3>{{ t("settings.backupsV2.upload.title") }}</h3>
        </div>
        <ChevronDown class="backup-v2__chevron" :size="18" aria-hidden="true" />
      </summary>
      <div class="backup-v2__panel-body">
        <p class="backup-v2__upload-desc">{{ t("settings.backupsV2.upload.description") }}</p>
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
      </div>
    </details>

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
  gap: 14px;
  padding-bottom: 28px;
  container-type: inline-size;
}

.backup-v2__hero-actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
}

.backup-v2__hero-actions span,
.backup-v2__next {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 9px;
  border: 1px solid var(--line);
  border-radius: var(--radius-pill);
  color: var(--muted);
  background: var(--surface-raised);
  font-size: 8.5px;
  font-weight: 620;
  white-space: nowrap;
}

.backup-v2__layout {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.backup-v2__panel,
.backup-v2__upload,
.backup-v2__history {
  min-width: 0;
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: var(--surface-raised);
}

.backup-v2__panel {
  display: block;
  padding: 16px;
}

.backup-v2__panel-header {
  display: flex;
  align-items: center;
  gap: 10px;
}

.backup-v2__panel > summary,
.backup-v2__upload > summary {
  list-style: none;
  cursor: pointer;
  user-select: none;
}

.backup-v2__panel > summary::-webkit-details-marker,
.backup-v2__upload > summary::-webkit-details-marker {
  display: none;
}

.backup-v2__panel > summary:focus-visible,
.backup-v2__upload > summary:focus-visible {
  border-radius: var(--radius-sm);
  outline: none;
  box-shadow: var(--focus-ring);
}

.backup-v2__chevron {
  flex: 0 0 auto;
  color: var(--muted);
  transition: transform var(--motion-duration-fast) var(--motion-ease-out);
}

.backup-v2__panel[open] > summary .backup-v2__chevron,
.backup-v2__upload[open] > summary .backup-v2__chevron {
  transform: rotate(180deg);
}

.backup-v2__panel-body {
  display: grid;
  align-content: start;
  gap: 11px;
  margin-top: 12px;
}

.backup-v2__panel-header > div {
  min-width: 0;
  flex: 1;
}

.backup-v2__panel-header h3,
.backup-v2__upload h3,
.backup-v2__history h3 {
  margin: 0;
  color: var(--ink);
  font-size: 12.5px;
  font-weight: 680;
  line-height: 1.3;
}

.backup-v2__panel-header .eyebrow,
.backup-v2__upload .eyebrow,
.backup-v2__history .eyebrow {
  margin: 0 0 2px;
  font-size: 8px;
  letter-spacing: 0.03em;
}

.backup-v2__icon,
.backup-v2__upload-icon,
.backup-v2__file-icon {
  display: grid;
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  place-items: center;
  border-radius: var(--radius-sm);
  color: var(--green);
  background: var(--green-soft);
}

.backup-v2__icon--schedule {
  color: var(--amber);
  background: var(--amber-soft);
}

.backup-v2__file-icon {
  color: var(--blue);
  background: var(--blue-soft);
}

.backup-v2__date-grid,
.backup-v2__secret-grid,
.backup-v2__schedule-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 9px;
}

.backup-v2__secret-grid--single {
  grid-template-columns: 1fr;
}

.backup-v2__schedule-grid {
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
}

.backup-v2__date-grid label > span,
.backup-v2__schedule-grid label > span,
.backup-v2__secret-grid label > span,
.backup-v2__upload-controls > label > span {
  display: block;
  margin-bottom: 4px;
  color: var(--muted);
  font-size: 9px;
  font-weight: 650;
}

.backup-v2 input:not([type="checkbox"]):not([type="file"]),
.backup-v2 select {
  width: 100%;
  min-height: 36px;
  padding: 0 10px;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  outline: 0;
  color: var(--ink);
  background: var(--surface);
  font-size: 11px;
  font-weight: 450;
  transition:
    border-color var(--motion-duration-fast) var(--motion-ease-out),
    box-shadow var(--motion-duration-fast) var(--motion-ease-out);
}

.backup-v2 input:not([type="checkbox"]):not([type="file"]):focus,
.backup-v2 select:focus {
  border-color: color-mix(in srgb, var(--blue) 55%, var(--line));
  box-shadow: var(--focus-ring);
}

.backup-v2 input[type="checkbox"] {
  width: 15px;
  height: 15px;
  flex: 0 0 auto;
  margin: 1px 0 0;
  accent-color: var(--blue);
}

.backup-v2__checks {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  align-items: start;
  gap: 8px;
}

.backup-v2__account-list {
  display: grid;
  max-height: 190px;
  gap: 2px;
  overflow: auto;
  padding: 5px;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: var(--surface);
}

.backup-v2__account-list .backup-v2__switch {
  padding: 6px 8px;
  border: 0;
  border-radius: var(--radius-xs);
  background: transparent;
}

.backup-v2__account-list .backup-v2__switch:hover {
  background: color-mix(in srgb, var(--ink) 4%, transparent);
}

.backup-v2__account-list .backup-v2__switch:has(input:checked) {
  background: color-mix(in srgb, var(--blue) 6%, transparent);
}

.backup-v2__account-list .backup-v2__switch strong {
  font-size: 9.5px;
  font-weight: 620;
}

.backup-v2__account-list .backup-v2__switch small {
  font-size: 8px;
  overflow-wrap: anywhere;
}

.backup-v2__panel-footer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
  padding-top: 10px;
  border-top: 1px solid var(--line);
}

.backup-v2__panel-footer > p {
  display: inline-flex;
  align-items: flex-start;
  gap: 6px;
  flex: 1 1 180px;
  margin: 0;
  color: var(--muted);
  font-size: 8.5px;
  line-height: 1.5;
}

.backup-v2__panel-footer > p svg {
  flex: 0 0 auto;
  margin-top: 1px;
}

.backup-v2__actions {
  display: flex;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
  margin-inline-start: auto;
}

.backup-v2 button {
  flex: 0 0 auto;
  white-space: nowrap;
}

.backup-v2__switch {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 11px;
  border: 1px solid var(--line);
  border-radius: var(--radius-sm);
  background: color-mix(in srgb, var(--ink) 3%, transparent);
  cursor: pointer;
  transition:
    border-color var(--motion-duration-fast) var(--motion-ease-out),
    background var(--motion-duration-fast) var(--motion-ease-out);
}

.backup-v2__switch:has(input:checked) {
  border-color: color-mix(in srgb, var(--blue) 22%, var(--line));
  background: color-mix(in srgb, var(--blue) 5%, transparent);
}

.backup-v2__switch > span {
  min-width: 0;
  display: grid;
  flex: 1;
  gap: 2px;
}

.backup-v2__switch strong {
  color: var(--ink-soft);
  font-size: 10px;
  font-weight: 650;
}

.backup-v2__switch small {
  color: var(--muted);
  font-size: 8px;
  line-height: 1.5;
}

.backup-v2__switch input[type="checkbox"] {
  position: absolute;
  width: 1px;
  height: 1px;
  margin: 0;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
}

.backup-v2__switch i {
  position: relative;
  width: 36px;
  height: 20px;
  flex: 0 0 auto;
  border-radius: var(--radius-pill);
  background: color-mix(in srgb, var(--ink) 16%, var(--surface-solid));
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--ink) 9%, transparent);
  transition: background var(--motion-duration-fast) var(--motion-ease-out);
}

.backup-v2__switch i::after {
  content: "";
  position: absolute;
  top: 3px;
  inset-inline-start: 3px;
  width: 14px;
  height: 14px;
  border-radius: var(--radius-round);
  background: #fff;
  box-shadow: 0 2px 6px rgba(22, 34, 50, 0.2);
  transition: transform var(--motion-duration-fast) var(--motion-ease-out);
}

.backup-v2__switch input[type="checkbox"]:checked + i {
  background: var(--blue);
}

.backup-v2__switch input[type="checkbox"]:checked + i::after {
  transform: translateX(16px);
}

:root[dir="rtl"] .backup-v2__switch input[type="checkbox"]:checked + i::after {
  transform: translateX(-16px);
}

.backup-v2__switch input[type="checkbox"]:focus-visible + i {
  outline: 2px solid var(--blue);
  outline-offset: 2px;
}

.backup-v2__key-input {
  display: flex;
  align-items: center;
  gap: 6px;
}

.backup-v2__key-input input {
  min-width: 0;
  flex: 1;
}

.backup-v2__key-input .button {
  min-height: 36px;
}

.backup-v2__generated-key {
  display: grid;
  gap: 7px;
  padding: 10px 11px;
  border: 1px solid color-mix(in srgb, var(--green) 26%, var(--line));
  border-radius: var(--radius-sm);
  background: color-mix(in srgb, var(--green) 5%, transparent);
}

.backup-v2__generated-key > span {
  color: var(--muted);
  font-size: 8.5px;
  font-weight: 650;
}

.backup-v2__generated-key code {
  color: var(--ink);
  font-family: ui-monospace, "SFMono-Regular", Menlo, Consolas, monospace;
  font-size: 10px;
  line-height: 1.55;
  overflow-wrap: anywhere;
  user-select: all;
}

.backup-v2__generated-key p {
  margin: 0;
  color: var(--muted);
  font-size: 8.5px;
  line-height: 1.5;
}

.backup-v2__generated-key-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.backup-reveal-enter-active,
.backup-reveal-leave-active {
  transition:
    opacity var(--motion-duration-fast) var(--motion-ease-out),
    transform var(--motion-duration-fast) var(--motion-ease-out);
}

.backup-reveal-enter-from,
.backup-reveal-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

.backup-v2__loading {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 18px 4px;
  color: var(--muted);
  font-size: 9.5px;
}

.backup-v2__warning {
  display: grid;
  gap: 2px;
  padding: 9px 11px;
  border: 1px solid color-mix(in srgb, var(--amber) 30%, var(--line));
  border-radius: var(--radius-sm);
  background: var(--amber-soft);
  color: var(--amber);
  font-size: 9px;
}

.backup-v2__warning strong {
  font-size: 9.5px;
}

.backup-v2__warning span {
  color: var(--ink-soft);
  overflow-wrap: anywhere;
}

.backup-v2__upload {
  display: block;
  padding: 16px;
}

.backup-v2__upload-desc {
  margin: 0;
  color: var(--muted);
  font-size: 9.5px;
  line-height: 1.55;
}

.backup-v2__upload-controls {
  display: grid;
  grid-template-columns: minmax(0, 1.2fr) minmax(170px, 0.8fr) auto;
  align-items: end;
  gap: 9px;
}

.backup-v2__file {
  display: flex;
  min-width: 0;
  min-height: 36px;
  align-items: center;
  gap: 7px;
  padding: 0 10px;
  overflow: hidden;
  border: 1px dashed var(--line-strong);
  border-radius: var(--radius-sm);
  color: var(--muted);
  background: color-mix(in srgb, var(--ink) 3%, transparent);
  font-size: 9.5px;
  font-weight: 500;
  cursor: pointer;
}

.backup-v2__file:hover {
  border-color: color-mix(in srgb, var(--blue) 45%, var(--line));
  color: var(--ink);
}

.backup-v2__file span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.backup-v2__file input {
  display: none;
}

.backup-v2__upload-note {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin: 0;
  color: var(--muted);
  font-size: 8.5px;
  line-height: 1.5;
}

.backup-v2__upload-note svg {
  flex: 0 0 auto;
  margin-top: 1px;
  color: var(--green);
}

.backup-v2__history {
  padding: 16px;
}

.backup-v2__history > header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 12px;
}

.backup-v2__history > header > span {
  color: var(--faint);
  font-size: 8.5px;
  white-space: nowrap;
}

.backup-v2__empty {
  display: grid;
  justify-items: center;
  gap: 5px;
  padding: 30px 16px;
  border: 1px dashed var(--line-strong);
  border-radius: var(--radius-sm);
  color: var(--faint);
  text-align: center;
}

.backup-v2__empty strong {
  color: var(--ink-soft);
  font-size: 10.5px;
}

.backup-v2__empty p {
  max-width: 400px;
  margin: 0;
  color: var(--muted);
  font-size: 9px;
  line-height: 1.55;
}

.backup-v2__cards {
  display: grid;
  gap: 9px;
}

.backup-v2__backup-card {
  display: grid;
  gap: 8px;
  padding: 12px;
  border: 1px solid var(--line);
  border-radius: var(--radius-md);
  background: color-mix(in srgb, var(--ink) 3%, transparent);
}

.backup-v2__backup-card > header {
  display: flex;
  align-items: center;
  gap: 9px;
}

.backup-v2__backup-card > header > div {
  display: grid;
  min-width: 0;
  flex: 1;
  gap: 1px;
}

.backup-v2__backup-card > header strong {
  overflow: hidden;
  color: var(--ink);
  font-size: 10.5px;
  font-weight: 650;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.backup-v2__backup-card > header small {
  color: var(--muted);
  font-size: 8.5px;
}

.backup-v2__file-icon {
  width: 32px;
  height: 32px;
  flex-basis: 32px;
}

.backup-v2__badge,
.backup-v2__tags > span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 7px;
  border-radius: var(--radius-pill);
  color: var(--muted);
  background: color-mix(in srgb, var(--ink) 6%, transparent);
  font-size: 7.5px;
  font-weight: 650;
  letter-spacing: 0.02em;
}

.backup-v2__badge--ok {
  color: var(--green);
  background: var(--green-soft);
}

.backup-v2__badge--key {
  color: var(--blue-deep);
  background: var(--blue-soft);
}

.backup-v2__tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.backup-v2__scope {
  margin: 0;
  color: var(--muted);
  font-size: 8.5px;
  line-height: 1.5;
}

.backup-v2__backup-card dl {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin: 0;
}

.backup-v2__backup-card dl div {
  display: flex;
  align-items: baseline;
  gap: 4px;
  padding: 3px 7px;
  border-radius: var(--radius-xs);
  background: color-mix(in srgb, var(--ink) 4%, transparent);
}

.backup-v2__backup-card dt {
  color: var(--faint);
  font-size: 7.5px;
}

.backup-v2__backup-card dd {
  margin: 0;
  color: var(--ink-soft);
  font-size: 9px;
  font-weight: 650;
}

.backup-v2__backup-card footer {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

.backup-v2__inline-confirm {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: flex-end;
  gap: 7px;
  padding: 10px 11px;
  border: 1px solid color-mix(in srgb, var(--blue) 24%, var(--line));
  border-radius: var(--radius-sm);
  background: color-mix(in srgb, var(--blue) 5%, transparent);
}

.backup-v2__inline-confirm--danger {
  border-color: color-mix(in srgb, var(--red) 26%, var(--line));
  background: color-mix(in srgb, var(--red) 5%, transparent);
}

.backup-v2__inline-confirm > div {
  display: grid;
  min-width: 0;
  flex: 1 1 210px;
  gap: 4px;
}

.backup-v2__inline-confirm strong {
  color: var(--ink);
  font-size: 9.5px;
  font-weight: 650;
}

.backup-v2__inline-confirm p {
  margin: 0;
  color: var(--muted);
  font-size: 8.5px;
  line-height: 1.5;
}

.backup-v2__inline-confirm input {
  max-width: 320px;
  min-height: 32px;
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

  .backup-v2__panel-footer > p {
    flex: 0 0 auto;
  }

  .backup-v2__panel-header {
    align-items: flex-start;
    flex-wrap: wrap;
  }

  .backup-v2__panel-footer .button,
  .backup-v2__inline-confirm .button {
    flex: 1 1 auto;
    justify-content: center;
  }
}
</style>
