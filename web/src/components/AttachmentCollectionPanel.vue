<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  CheckCircle2,
  CircleAlert,
  Download,
  FileText,
  Files,
  Filter,
  History,
  LoaderCircle,
  Package,
  Paperclip,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Sparkles,
  Trash2,
  X,
} from "lucide-vue-next";
import { aiAssistantFeatureEnabled, generateAIAttachmentFilter } from "../ai";
import { api, ApiError } from "../api";
import { addToast, errorMessage } from "../workspace";
import { fileSize, relativeTime } from "../format";
import type {
  AttachmentCollectionFilter,
  AttachmentCollectionFilterRule,
  AttachmentCollectionItem,
  AttachmentCollectionOptions,
  AttachmentCollectionResult,
  AttachmentDownloadRecord,
  AIAttachmentFilterLevel,
} from "../types";

const { t } = useI18n();
const previewLimit = 200;

const options = ref<AttachmentCollectionOptions | null>(null);
const optionsLoading = ref(false);
const optionsError = ref("");
const keywordText = ref("");
const senderText = ref("");
const filterText = ref("");
const selectedChannels = ref<string[]>([]);
const result = ref<AttachmentCollectionResult | null>(null);
const selectedIds = ref<string[]>([]);
const querying = ref(false);
const downloading = ref(false);
const downloadMode = ref<"zip" | "files">("zip");
const downloadProgress = ref("");
const error = ref("");
const rules = ref<AttachmentCollectionFilterRule[]>([]);
const rulesError = ref("");
const ruleName = ref("");
const savingRule = ref(false);
const appliedRuleId = ref("");
const downloadQuery = ref("");
const downloads = ref<AttachmentDownloadRecord[]>([]);
const downloadsLoading = ref(false);
const downloadsError = ref("");
const aiCriteria = ref("");
const aiLevel = ref<AIAttachmentFilterLevel>("standard");
const aiFiltering = ref(false);
const aiFilterError = ref("");
const aiFilterNotice = ref("");
let downloadSearchTimer: number | undefined;
let downloadsRequest = 0;

const accounts = computed(() => options.value?.accounts ?? []);
const senders = computed(() => options.value?.senders ?? []);
const previewItems = computed(() => result.value?.items.slice(0, previewLimit) ?? []);
const hasSources = computed(() => accounts.value.length > 0);
const busy = computed(
  () => querying.value || downloading.value || optionsLoading.value || aiFiltering.value,
);
const selectedSet = computed(() => new Set(selectedIds.value));
const aiFilterEnabled = computed(() => aiAssistantFeatureEnabled("attachmentFilter"));
const aiLevelOptions = computed(() => [
  {
    id: "light" as AIAttachmentFilterLevel,
    label: t("settings.attachments.ai.levels.light"),
    note: t("settings.attachments.ai.levels.lightNote"),
  },
  {
    id: "standard" as AIAttachmentFilterLevel,
    label: t("settings.attachments.ai.levels.standard"),
    note: t("settings.attachments.ai.levels.standardNote"),
  },
  {
    id: "strict" as AIAttachmentFilterLevel,
    label: t("settings.attachments.ai.levels.strict"),
    note: t("settings.attachments.ai.levels.strictNote"),
  },
]);
const selectionIsAll = computed(
  () =>
    Boolean(result.value) &&
    result.value!.items.length > 0 &&
    selectedIds.value.length === result.value!.items.length,
);
const selectedItems = computed(() => {
  if (!result.value) return [];
  if (selectionIsAll.value) return result.value.items;
  const selected = selectedSet.value;
  return result.value.items.filter((item) => selected.has(item.attachmentId));
});
const selectedBytes = computed(() =>
  selectedItems.value.reduce((total, item) => total + item.size, 0),
);
const maxArchiveBytes = computed(() => options.value?.limits.maxArchiveBytes ?? 0);
const downloadTooLarge = computed(
  () =>
    Boolean(result.value) &&
    maxArchiveBytes.value > 0 &&
    selectedBytes.value > maxArchiveBytes.value,
);
const downloadUnavailable = computed(
  () =>
    !hasSources.value ||
    busy.value ||
    Boolean(
      result.value &&
        (result.value.truncated || selectedItems.value.length === 0 || downloadTooLarge.value),
    ),
);
const downloadButtonLabel = computed(() => {
  const hasPreview = result.value !== null;
  const subset = hasPreview && !selectionIsAll.value;
  if (downloadMode.value === "zip") {
    return subset
      ? t("settings.attachments.downloadSelectedZip", { count: selectedItems.value.length })
      : t("settings.attachments.downloadAllZip");
  }
  return subset
    ? t("settings.attachments.downloadSelectedFiles", { count: selectedItems.value.length })
    : t("settings.attachments.downloadAllFiles");
});

function resetResult(): void {
  result.value = null;
  selectedIds.value = [];
  error.value = "";
}

function handleFilterChange(): void {
  appliedRuleId.value = "";
  resetResult();
}

function isChannelSelected(channel: string): boolean {
  return selectedChannels.value.includes(channel);
}

function setChannel(channel: string, event: Event): void {
  const checked = (event.target as HTMLInputElement).checked;
  if (checked) {
    if (!selectedChannels.value.includes(channel)) {
      selectedChannels.value = [...selectedChannels.value, channel];
    }
  } else {
    selectedChannels.value = selectedChannels.value.filter((value) => value !== channel);
  }
  handleFilterChange();
}

function clearChannels(): void {
  selectedChannels.value = [];
  handleFilterChange();
}

function splitConditions(value: string): string[] {
  return value
    .split(/[\n,，;；]+/)
    .map((part) => part.trim())
    .filter(Boolean);
}

function splitSenderEmails(value: string): string[] {
  return value
    .split(/[\s,，;；]+/)
    .map((part) => part.trim())
    .filter(Boolean);
}

function buildFilter(): AttachmentCollectionFilter {
  const keywords = splitConditions(keywordText.value);
  const senderEmails = splitSenderEmails(senderText.value);
  const filePatterns = splitConditions(filterText.value);
  return {
    ...(keywords.length ? { keywords } : {}),
    ...(senderEmails.length ? { senderEmails } : {}),
    ...(filePatterns.length ? { filePatterns } : {}),
    ...(selectedChannels.value.length ? { sourceChannels: selectedChannels.value } : {}),
  };
}

function buildDownloadFilter(): AttachmentCollectionFilter {
  const filter = buildFilter();
  if (
    result.value &&
    selectedIds.value.length > 0 &&
    selectedIds.value.length < result.value.items.length
  ) {
    filter.attachmentIds = [...selectedIds.value];
  }
  return filter;
}

function appendUniqueConditions(
  current: string,
  additions: string[],
  maximum: number,
): { text: string; added: number } {
  if (!additions.length) return { text: current, added: 0 };
  const merged = splitConditions(current);
  const seen = new Set(merged.map((value) => value.toLocaleLowerCase()));
  let added = 0;
  for (const value of additions) {
    if (merged.length >= maximum) break;
    const condition = value.trim();
    const key = condition.toLocaleLowerCase();
    if (!condition || seen.has(key)) continue;
    seen.add(key);
    merged.push(condition);
    added += 1;
  }
  return { text: added ? merged.join(", ") : current, added };
}

function chooseAILevel(level: AIAttachmentFilterLevel): void {
  aiLevel.value = level;
  clearAIStatus();
}

function clearAIStatus(): void {
  aiFilterError.value = "";
  aiFilterNotice.value = "";
}

async function generateAIFilter(): Promise<void> {
  const criteria = aiCriteria.value.trim();
  if (!criteria || aiFiltering.value) return;
  aiFiltering.value = true;
  clearAIStatus();
  try {
    const generated = await generateAIAttachmentFilter({
      criteria,
      level: aiLevel.value,
    });
    const keywords = appendUniqueConditions(keywordText.value, generated.keywords, 32);
    const patterns = appendUniqueConditions(filterText.value, generated.filePatterns, 32);
    keywordText.value = keywords.text;
    filterText.value = patterns.text;
    handleFilterChange();
    if (keywords.added || patterns.added) {
      aiFilterNotice.value = t("settings.attachments.ai.generated", {
        keywords: keywords.added,
        patterns: patterns.added,
      });
    } else {
      aiFilterNotice.value = t("settings.attachments.ai.noNew");
    }
  } catch (cause) {
    aiFilterError.value = collectionError(cause);
  } finally {
    aiFiltering.value = false;
  }
}

function collectionError(cause: unknown): string {
  if (cause instanceof ApiError) {
    switch (cause.code) {
      case "ATTACHMENT_COLLECTION_EMPTY":
        return t("settings.attachments.errors.empty");
      case "ATTACHMENT_COLLECTION_TOO_MANY":
        return t("settings.attachments.errors.tooMany");
      case "ATTACHMENT_COLLECTION_TOO_LARGE":
        return t("settings.attachments.errors.tooLarge");
      case "ATTACHMENT_COLLECTION_CHANGED":
        return t("settings.attachments.errors.changed");
      case "NOT_FOUND":
        return t("settings.attachments.errors.missing");
      case "VALIDATION_ERROR":
        return cause.message;
    }
    return cause.message || errorMessage(cause);
  }
  return errorMessage(cause);
}

async function loadOptions(): Promise<void> {
  if (optionsLoading.value) return;
  optionsLoading.value = true;
  optionsError.value = "";
  try {
    options.value = await api.get<AttachmentCollectionOptions>(
      "/api/v1/attachments/collection/options",
    );
  } catch (cause) {
    options.value = null;
    optionsError.value = collectionError(cause);
  } finally {
    optionsLoading.value = false;
  }
}

async function queryCollection(): Promise<void> {
  const next = await api.post<AttachmentCollectionResult>(
    "/api/v1/attachments/collection/query",
    buildFilter(),
  );
  result.value = next;
  selectedIds.value = next.items.map((item) => item.attachmentId);
}

async function runQuery(): Promise<void> {
  if (busy.value || !hasSources.value) return;
  querying.value = true;
  error.value = "";
  try {
    await queryCollection();
  } catch (cause) {
    result.value = null;
    selectedIds.value = [];
    error.value = collectionError(cause);
  } finally {
    querying.value = false;
  }
}

function resetFilters(): void {
  keywordText.value = "";
  senderText.value = "";
  filterText.value = "";
  selectedChannels.value = [];
  appliedRuleId.value = "";
  aiCriteria.value = "";
  aiFilterError.value = "";
  aiFilterNotice.value = "";
  resetResult();
}

function toggleSelected(attachmentId: string): void {
  if (selectedSet.value.has(attachmentId)) {
    selectedIds.value = selectedIds.value.filter((value) => value !== attachmentId);
  } else {
    selectedIds.value = [...selectedIds.value, attachmentId];
  }
}

function toggleSelectAll(): void {
  if (!result.value) return;
  if (selectionIsAll.value) {
    selectedIds.value = [];
  } else {
    selectedIds.value = result.value.items.map((item) => item.attachmentId);
  }
}

function isSenderSelected(email: string): boolean {
  return splitSenderEmails(senderText.value).some(
    (value) => value.toLowerCase() === email.toLowerCase(),
  );
}

function toggleSender(email: string): void {
  const current = splitSenderEmails(senderText.value);
  const exists = current.some((value) => value.toLowerCase() === email.toLowerCase());
  senderText.value = (
    exists
      ? current.filter((value) => value.toLowerCase() !== email.toLowerCase())
      : [...current, email]
  ).join(", ");
  handleFilterChange();
}

function ruleSummary(rule: AttachmentCollectionFilterRule): string {
  const parts: string[] = [];
  const keywords = rule.filter.keywords ?? [];
  const senderEmails = rule.filter.senderEmails ?? [];
  const patterns = rule.filter.filePatterns ?? [];
  const channels = rule.filter.sourceChannels ?? [];
  if (keywords.length) parts.push(keywords.join(" / "));
  if (senderEmails.length) parts.push(senderEmails.join(" / "));
  if (patterns.length) parts.push(patterns.join(" / "));
  if (channels.length) {
    parts.push(t("settings.attachments.selectedSources", { count: channels.length }));
  }
  return parts.length ? parts.join(" · ") : t("settings.attachments.rules.summaryAll");
}

async function loadRules(): Promise<void> {
  rulesError.value = "";
  try {
    rules.value = (
      await api.get<{ items: AttachmentCollectionFilterRule[] }>(
        "/api/v1/attachments/collection/rules",
      )
    ).items;
  } catch (cause) {
    rulesError.value = collectionError(cause);
  }
}

async function saveRule(): Promise<void> {
  const name = ruleName.value.trim();
  if (!name || savingRule.value) return;
  savingRule.value = true;
  rulesError.value = "";
  try {
    const saved = await api.post<AttachmentCollectionFilterRule>(
      "/api/v1/attachments/collection/rules",
      { name, filter: buildFilter() },
    );
    rules.value = [saved, ...rules.value.filter((rule) => rule.id !== saved.id)];
    ruleName.value = "";
    appliedRuleId.value = saved.id;
    addToast(t("settings.attachments.rules.saved", { name: saved.name }), "success");
  } catch (cause) {
    rulesError.value = collectionError(cause);
  } finally {
    savingRule.value = false;
  }
}

function applyRule(rule: AttachmentCollectionFilterRule): void {
  const validChannels = new Set<string>();
  for (const account of accounts.value) {
    validChannels.add(`account:${account.id}`);
    for (const folder of account.folders) {
      validChannels.add(`folder:${folder.id}`);
    }
  }
  keywordText.value = (rule.filter.keywords ?? []).join(", ");
  senderText.value = (rule.filter.senderEmails ?? []).join(", ");
  filterText.value = (rule.filter.filePatterns ?? []).join(", ");
  selectedChannels.value = (rule.filter.sourceChannels ?? []).filter((channel) =>
    validChannels.has(channel),
  );
  appliedRuleId.value = rule.id;
  addToast(t("settings.attachments.rules.applied", { name: rule.name }), "success");
  void runQuery();
}

async function deleteRule(rule: AttachmentCollectionFilterRule): Promise<void> {
  rulesError.value = "";
  try {
    await api.delete(`/api/v1/attachments/collection/rules/${encodeURIComponent(rule.id)}`);
    rules.value = rules.value.filter((value) => value.id !== rule.id);
    if (appliedRuleId.value === rule.id) appliedRuleId.value = "";
    addToast(t("settings.attachments.rules.deleted", { name: rule.name }), "success");
  } catch (cause) {
    rulesError.value = collectionError(cause);
  }
}

async function downloadCollection(): Promise<void> {
  if (downloadUnavailable.value) return;
  downloading.value = true;
  downloadProgress.value = "";
  error.value = "";
  try {
    if (downloadMode.value === "zip") {
      const saved = await api.saveAttachmentCollection(buildDownloadFilter());
      if (saved) {
        addToast(
          result.value && !selectionIsAll.value
            ? t("settings.attachments.toast.downloadedSelected", {
                count: selectedItems.value.length,
              })
            : t("settings.attachments.toast.downloaded"),
          "success",
        );
        await loadDownloads();
      }
      return;
    }
    if (!result.value) {
      await queryCollection();
    }
    const current = result.value;
    if (!current || current.totalCount === 0) {
      error.value = t("settings.attachments.errors.empty");
      return;
    }
    if (current.truncated) {
      error.value = t("settings.attachments.errors.tooMany");
      return;
    }
    if (downloadTooLarge.value) {
      error.value = t("settings.attachments.errors.tooLarge");
      return;
    }
    const targetItems = selectedItems.value;
    if (targetItems.length === 0) return;
    const savedCount = await api.saveAttachmentCollectionFiles(
      buildDownloadFilter(),
      targetItems,
      (done, total) => {
        downloadProgress.value = t("settings.attachments.downloadingFiles", { done, total });
      },
    );
    if (savedCount > 0) {
      addToast(t("settings.attachments.toast.downloadedFiles", { count: savedCount }), "success");
      await loadDownloads();
    }
  } catch (cause) {
    error.value = collectionError(cause);
  } finally {
    downloading.value = false;
    downloadProgress.value = "";
  }
}

async function downloadSingle(
  attachmentId: string,
  filename: string,
  area: "preview" | "history",
): Promise<void> {
  if (area === "preview") error.value = "";
  else downloadsError.value = "";
  try {
    const saved = await api.saveAttachment(attachmentId, filename);
    if (saved) {
      addToast(t("settings.attachments.toast.downloadedOne", { name: filename }), "success");
      await loadDownloads();
    }
  } catch (cause) {
    if (area === "preview") error.value = collectionError(cause);
    else downloadsError.value = collectionError(cause);
  }
}

async function loadDownloads(): Promise<void> {
  const requestID = ++downloadsRequest;
  downloadsLoading.value = true;
  downloadsError.value = "";
  try {
    const query = downloadQuery.value.trim();
    const path = query
      ? `/api/v1/attachments/collection/downloads?q=${encodeURIComponent(query)}&limit=100`
      : "/api/v1/attachments/collection/downloads?limit=100";
    const response = await api.get<{ items: AttachmentDownloadRecord[] }>(path);
    if (requestID !== downloadsRequest) return;
    downloads.value = response.items;
  } catch (cause) {
    if (requestID !== downloadsRequest) return;
    downloadsError.value = collectionError(cause);
  } finally {
    if (requestID === downloadsRequest) downloadsLoading.value = false;
  }
}

function onDownloadQueryInput(): void {
  if (downloadSearchTimer !== undefined) {
    window.clearTimeout(downloadSearchTimer);
  }
  downloadSearchTimer = window.setTimeout(() => {
    downloadSearchTimer = undefined;
    void loadDownloads();
  }, 260);
}

function clearDownloadQuery(): void {
  downloadQuery.value = "";
  if (downloadSearchTimer !== undefined) {
    window.clearTimeout(downloadSearchTimer);
    downloadSearchTimer = undefined;
  }
  void loadDownloads();
}

function searchDownloadsNow(): void {
  if (downloadSearchTimer !== undefined) {
    window.clearTimeout(downloadSearchTimer);
    downloadSearchTimer = undefined;
  }
  void loadDownloads();
}

onMounted(() => {
  void loadOptions();
  void loadRules();
  void loadDownloads();
});

onBeforeUnmount(() => {
  if (downloadSearchTimer !== undefined) {
    window.clearTimeout(downloadSearchTimer);
  }
});
</script>

<template>
  <section
    class="appearance-section attachment-collection"
    aria-labelledby="attachment-collection-title"
  >
    <div class="appearance-section__heading">
      <div>
        <p class="eyebrow">{{ t("settings.attachments.eyebrow") }}</p>
        <h3 id="attachment-collection-title">{{ t("settings.attachments.title") }}</h3>
        <p>{{ t("settings.attachments.description") }}</p>
      </div>
      <span class="security-chip">
        <Paperclip :size="13" /> {{ t("settings.attachments.localOnly") }}
      </span>
    </div>

    <div class="attachment-collection__body">
      <p v-if="optionsError" class="form-error" role="alert">
        <CircleAlert :size="15" />
        <span>{{ optionsError }}</span>
        <button class="button button--soft button--compact" type="button" @click="loadOptions">
          <RefreshCw :size="14" /> {{ t("settings.attachments.retry") }}
        </button>
      </p>

      <p v-else-if="optionsLoading" class="attachment-collection__empty" role="status">
        <LoaderCircle :size="20" class="spinning" />
        <span>{{ t("settings.attachments.loadingSources") }}</span>
      </p>

      <template v-else>
        <template v-if="hasSources">
          <section v-if="aiFilterEnabled" class="attachment-collection__ai">
            <header class="attachment-collection__ai-header">
              <span class="attachment-collection__ai-mark" aria-hidden="true">
                <Sparkles :size="17" />
              </span>
              <span>
                <strong>{{ t("settings.attachments.ai.title") }}</strong>
                <small>{{ t("settings.attachments.ai.description") }}</small>
              </span>
            </header>
            <label class="ai-field">
              <span>{{ t("settings.attachments.ai.criteria") }}</span>
              <input
                v-model="aiCriteria"
                type="text"
                maxlength="500"
                autocomplete="off"
                :placeholder="t('settings.attachments.ai.criteriaPlaceholder')"
                :disabled="busy"
                @input="clearAIStatus()"
              />
              <small>{{ t("settings.attachments.ai.criteriaNote") }}</small>
            </label>
            <div
              class="attachment-collection__ai-levels"
              role="group"
              :aria-label="t('settings.attachments.ai.levelLabel')"
            >
              <button
                v-for="option in aiLevelOptions"
                :key="option.id"
                type="button"
                class="attachment-collection__ai-level"
                :class="{ 'is-active': aiLevel === option.id }"
                :aria-pressed="aiLevel === option.id"
                :disabled="busy"
                @click="chooseAILevel(option.id)"
              >
                <strong>{{ option.label }}</strong>
                <small>{{ option.note }}</small>
              </button>
            </div>
            <footer class="attachment-collection__ai-footer">
              <p>{{ t("settings.attachments.ai.privacy") }}</p>
              <button
                class="button button--soft button--compact"
                type="button"
                :disabled="busy || !aiCriteria.trim()"
                @click="generateAIFilter"
              >
                <LoaderCircle v-if="aiFiltering" :size="14" class="spinning" />
                <Sparkles v-else :size="14" />
                {{
                  aiFiltering
                    ? t("settings.attachments.ai.generating")
                    : t("settings.attachments.ai.generate")
                }}
              </button>
            </footer>
            <p v-if="aiFilterError" class="attachment-collection__ai-message is-error" role="alert">
              <CircleAlert :size="14" />
              {{ aiFilterError }}
            </p>
            <p
              v-else-if="aiFilterNotice"
              class="attachment-collection__ai-message is-success"
              role="status"
            >
              <CheckCircle2 :size="14" />
              {{ aiFilterNotice }}
            </p>
          </section>

          <label class="ai-field">
            <span>{{ t("settings.attachments.keywords") }}</span>
            <input
              v-model="keywordText"
              type="text"
              maxlength="2000"
              spellcheck="false"
              autocomplete="off"
              :placeholder="t('settings.attachments.keywordsPlaceholder')"
              :disabled="busy"
              @input="handleFilterChange"
            />
            <small>{{ t("settings.attachments.keywordsNote") }}</small>
          </label>

          <label class="ai-field">
            <span>{{ t("settings.attachments.senderEmails") }}</span>
            <input
              v-model="senderText"
              type="text"
              maxlength="2000"
              spellcheck="false"
              autocomplete="off"
              :placeholder="t('settings.attachments.senderEmailsPlaceholder')"
              :disabled="busy"
              @input="handleFilterChange"
            />
            <small>{{ t("settings.attachments.senderEmailsNote") }}</small>
          </label>

          <div v-if="senders.length" class="attachment-collection__sender-suggestions">
            <span>{{ t("settings.attachments.senderSuggestions") }}</span>
            <div class="attachment-collection__sender-chips">
              <button
                v-for="sender in senders.slice(0, 8)"
                :key="sender.email"
                class="attachment-collection__sender-chip"
                :class="{ 'is-active': isSenderSelected(sender.email) }"
                type="button"
                :disabled="busy"
                :aria-pressed="isSenderSelected(sender.email)"
                :title="sender.email"
                @click="toggleSender(sender.email)"
              >
                {{ sender.name || sender.email }}
                <small>({{ sender.attachmentCount }})</small>
              </button>
            </div>
          </div>

          <label class="ai-field attachment-collection__patterns">
            <span>{{ t("settings.attachments.patterns") }}</span>
            <input
              v-model="filterText"
              type="text"
              maxlength="2000"
              spellcheck="false"
              autocomplete="off"
              :placeholder="t('settings.attachments.patternsPlaceholder')"
              :disabled="busy"
              @input="handleFilterChange"
            />
            <small>{{ t("settings.attachments.patternsNote") }}</small>
          </label>

          <details class="attachment-collection__sources">
            <summary>
              <span>{{ t("settings.attachments.sources") }}</span>
              <small>
                {{
                  selectedChannels.length
                    ? t("settings.attachments.selectedSources", {
                        count: selectedChannels.length,
                      })
                    : t("settings.attachments.allSources")
                }}
              </small>
            </summary>
            <div class="attachment-collection__sources-body">
              <div class="attachment-collection__source-summary">
                <span>{{ t("settings.attachments.sourcesNote") }}</span>
                <button
                  v-if="selectedChannels.length"
                  class="button button--quiet button--compact"
                  type="button"
                  :disabled="busy"
                  @click="clearChannels"
                >
                  <X :size="14" />
                  {{ t("settings.attachments.clearSources") }}
                </button>
              </div>
              <div class="attachment-collection__accounts">
                <section v-for="account in accounts" :key="account.id">
                  <label class="attachment-collection__source">
                    <input
                      type="checkbox"
                      :checked="isChannelSelected(`account:${account.id}`)"
                      :disabled="busy"
                      @change="setChannel(`account:${account.id}`, $event)"
                    />
                    <span>
                      <strong>{{ account.name }}</strong>
                      <small>
                        {{ account.email }} ·
                        {{
                          t("settings.attachments.attachmentCount", {
                            count: account.attachmentCount,
                          })
                        }}
                      </small>
                    </span>
                  </label>
                  <div v-if="account.folders.length" class="attachment-collection__folders">
                    <label
                      v-for="folder in account.folders"
                      :key="folder.id"
                      class="attachment-collection__folder"
                    >
                      <input
                        type="checkbox"
                        :checked="isChannelSelected(`folder:${folder.id}`)"
                        :disabled="busy"
                        @change="setChannel(`folder:${folder.id}`, $event)"
                      />
                      <span>
                        {{ folder.name }}
                        <small>({{ folder.attachmentCount }})</small>
                      </span>
                    </label>
                  </div>
                </section>
              </div>
            </div>
          </details>

          <div class="attachment-collection__filter-actions">
            <button
              class="button button--ghost"
              type="button"
              :disabled="busy || !hasSources"
              @click="runQuery"
            >
              <LoaderCircle v-if="querying" :size="16" class="spinning" />
              <Search v-else :size="16" />
              {{
                querying
                  ? t("settings.attachments.searching")
                  : t("settings.attachments.search")
              }}
            </button>
            <button
              class="button button--quiet button--compact"
              type="button"
              :disabled="busy"
              @click="resetFilters"
            >
              <RotateCcw :size="14" />
              {{ t("settings.attachments.resetFilters") }}
            </button>
          </div>

          <section
            class="attachment-collection__rules"
            aria-labelledby="attachment-filter-rules-title"
          >
            <div class="attachment-collection__subsection-heading">
              <div>
                <h4 id="attachment-filter-rules-title">
                  <Filter :size="14" />
                  {{ t("settings.attachments.rules.title") }}
                </h4>
                <p class="form-help">{{ t("settings.attachments.rules.hint") }}</p>
              </div>
            </div>
            <div v-if="rules.length" class="attachment-collection__rule-list">
              <div
                v-for="rule in rules"
                :key="rule.id"
                class="attachment-collection__rule"
                :class="{ 'is-active': appliedRuleId === rule.id }"
              >
                <button
                  class="attachment-collection__rule-apply"
                  type="button"
                  :disabled="busy"
                  :aria-pressed="appliedRuleId === rule.id"
                  @click="applyRule(rule)"
                >
                  <Filter :size="13" />
                  <span class="attachment-collection__rule-copy">
                    <strong>{{ rule.name }}</strong>
                    <small>{{ ruleSummary(rule) }}</small>
                  </span>
                </button>
                <button
                  class="icon-button icon-button--quiet"
                  type="button"
                  :disabled="busy"
                  :aria-label="t('settings.attachments.rules.delete', { name: rule.name })"
                  :title="t('settings.attachments.rules.delete', { name: rule.name })"
                  @click="deleteRule(rule)"
                >
                  <Trash2 :size="14" />
                </button>
              </div>
            </div>
            <p v-else class="form-help">{{ t("settings.attachments.rules.empty") }}</p>
            <div class="attachment-collection__rule-form">
              <input
                v-model="ruleName"
                type="text"
                maxlength="60"
                :placeholder="t('settings.attachments.rules.namePlaceholder')"
                :aria-label="t('settings.attachments.rules.namePlaceholder')"
                :disabled="savingRule"
                @keyup.enter="saveRule"
              />
              <button
                class="button button--soft button--compact"
                type="button"
                :disabled="savingRule || !ruleName.trim()"
                @click="saveRule"
              >
                <LoaderCircle v-if="savingRule" :size="14" class="spinning" />
                <Plus v-else :size="14" />
                {{ t("settings.attachments.rules.add") }}
              </button>
            </div>
            <p v-if="rulesError" class="form-error" role="alert">
              <CircleAlert :size="15" />
              <span>{{ rulesError }}</span>
              <button class="button button--soft button--compact" type="button" @click="loadRules">
                <RefreshCw :size="14" /> {{ t("settings.attachments.retry") }}
              </button>
            </p>
          </section>

          <div class="attachment-collection__download">
            <fieldset class="attachment-collection__mode">
              <legend>{{ t("settings.attachments.downloadMode") }}</legend>
              <div class="attachment-collection__mode-options">
                <label :class="{ 'is-active': downloadMode === 'zip' }">
                  <input
                    v-model="downloadMode"
                    type="radio"
                    name="attachment-download-mode"
                    value="zip"
                    :disabled="busy"
                  />
                  <Package :size="14" />
                  {{ t("settings.attachments.downloadModeZip") }}
                </label>
                <label :class="{ 'is-active': downloadMode === 'files' }">
                  <input
                    v-model="downloadMode"
                    type="radio"
                    name="attachment-download-mode"
                    value="files"
                    :disabled="busy"
                  />
                  <Files :size="14" />
                  {{ t("settings.attachments.downloadModeFiles") }}
                </label>
              </div>
            </fieldset>
            <button
              class="button button--primary attachment-collection__download-button"
              type="button"
              :disabled="downloadUnavailable"
              @click="downloadCollection"
            >
              <LoaderCircle v-if="downloading" :size="16" class="spinning" />
              <Download v-else :size="16" />
              <span>{{ downloadProgress || downloadButtonLabel }}</span>
            </button>
            <p v-if="downloadMode === 'files'" class="form-help">
              {{ t("settings.attachments.filesHint") }}
            </p>
          </div>

          <p v-if="error" class="form-error" role="alert">
            <CircleAlert :size="15" />
            <span>{{ error }}</span>
          </p>

          <div v-if="result" class="attachment-collection__result">
            <p class="attachment-collection__summary" role="status">
              <CheckCircle2 v-if="result.totalCount > 0" :size="15" />
              <CircleAlert v-else :size="15" />
              <span>
                {{
                  t("settings.attachments.resultSummary", {
                    count: result.totalCount,
                    size: fileSize(result.totalBytes),
                  })
                }}
              </span>
            </p>
            <p v-if="result.truncated" class="attachment-collection__warning" role="alert">
              <CircleAlert :size="15" />
              <span>
                {{ t("settings.attachments.truncated", { limit: options?.limits.maxItems ?? 0 }) }}
              </span>
            </p>
            <p v-if="downloadTooLarge" class="attachment-collection__warning" role="alert">
              <CircleAlert :size="15" />
              <span>{{ t("settings.attachments.errors.tooLarge") }}</span>
            </p>
            <p v-if="result.items.length > previewItems.length" class="form-help">
              {{
                t("settings.attachments.previewLimit", {
                  shown: previewItems.length,
                  total: result.items.length,
                })
              }}
            </p>

            <template v-if="result.totalCount > 0">
              <div class="attachment-collection__selection-bar">
                <label class="attachment-collection__select-all">
                  <input
                    type="checkbox"
                    :checked="selectionIsAll"
                    :disabled="busy"
                    @change="toggleSelectAll"
                  />
                  <span>
                    {{
                      t("settings.attachments.selectionSummary", {
                        selected: selectedItems.length,
                        total: result.items.length,
                      })
                    }}
                  </span>
                </label>
                <button
                  class="button button--quiet button--compact"
                  type="button"
                  :disabled="busy"
                  @click="toggleSelectAll"
                >
                  {{
                    selectionIsAll
                      ? t("settings.attachments.clearSelection")
                      : t("settings.attachments.selectAll")
                  }}
                </button>
              </div>

              <div v-if="previewItems.length" class="attachment-collection__list">
                <article
                  v-for="item in previewItems"
                  :key="item.attachmentId"
                  :class="{ 'is-selected': selectedSet.has(item.attachmentId) }"
                >
                  <input
                    class="attachment-collection__item-check"
                    type="checkbox"
                    :checked="selectedSet.has(item.attachmentId)"
                    :disabled="busy"
                    :aria-label="
                      t('settings.attachments.selectItem', { name: item.filename })
                    "
                    @change="toggleSelected(item.attachmentId)"
                  />
                  <span class="attachment-collection__file-icon" aria-hidden="true">
                    <Paperclip :size="16" />
                  </span>
                  <div class="attachment-collection__file-copy">
                    <strong>{{ item.filename }}</strong>
                    <p>
                      <template v-if="item.senderName || item.senderEmail">
                        {{ item.senderName || item.senderEmail }}
                        <template v-if="item.senderName && item.senderEmail">
                          · {{ item.senderEmail }}
                        </template>
                        ·
                      </template>
                      {{ item.accountName }} · {{ item.folderName }}
                    </p>
                    <p>{{ item.subject }}</p>
                    <small>{{ relativeTime(item.receivedAt) }} · {{ fileSize(item.size) }}</small>
                  </div>
                  <button
                    class="icon-button"
                    type="button"
                    :disabled="busy"
                    :aria-label="t('settings.attachments.downloadOne', { name: item.filename })"
                    :title="t('settings.attachments.downloadOne', { name: item.filename })"
                    @click="downloadSingle(item.attachmentId, item.filename, 'preview')"
                  >
                    <Download :size="16" />
                  </button>
                </article>
              </div>
            </template>
          </div>
        </template>

        <p v-else class="attachment-collection__empty">
          <FileText :size="20" />
          <span>{{ t("settings.attachments.noSources") }}</span>
        </p>

        <section
          class="attachment-collection__history"
          aria-labelledby="attachment-download-history-title"
        >
          <div class="attachment-collection__subsection-heading">
            <div>
              <h4 id="attachment-download-history-title">
                <History :size="14" />
                {{ t("settings.attachments.history.title") }}
              </h4>
              <p class="form-help">{{ t("settings.attachments.history.description") }}</p>
            </div>
          </div>
          <div class="attachment-collection__history-search">
            <Search :size="15" aria-hidden="true" />
            <input
              v-model="downloadQuery"
              type="search"
              maxlength="200"
              autocomplete="off"
              :placeholder="t('settings.attachments.history.searchPlaceholder')"
              :aria-label="t('settings.attachments.history.searchPlaceholder')"
              @input="onDownloadQueryInput"
              @keyup.enter="searchDownloadsNow"
            />
            <button
              v-if="downloadQuery"
              class="icon-button icon-button--quiet"
              type="button"
              :aria-label="t('settings.attachments.history.clearSearch')"
              :title="t('settings.attachments.history.clearSearch')"
              @click="clearDownloadQuery"
            >
              <X :size="14" />
            </button>
          </div>
          <p v-if="downloadsError" class="form-error" role="alert">
            <CircleAlert :size="15" />
            <span>{{ downloadsError }}</span>
            <button class="button button--soft button--compact" type="button" @click="loadDownloads">
              <RefreshCw :size="14" /> {{ t("settings.attachments.retry") }}
            </button>
          </p>
          <p v-else-if="downloadsLoading" class="attachment-collection__empty" role="status">
            <LoaderCircle :size="18" class="spinning" />
            <span>{{ t("settings.attachments.history.searching") }}</span>
          </p>
          <p v-else-if="!downloads.length" class="attachment-collection__empty">
            <History :size="18" />
            <span>
              {{
                downloadQuery.trim()
                  ? t("settings.attachments.history.noMatches")
                  : t("settings.attachments.history.empty")
              }}
            </span>
          </p>
          <div v-else class="attachment-collection__list attachment-collection__history-list">
            <article
              v-for="item in downloads"
              :key="item.attachmentId"
              :class="{ 'is-unavailable': !item.available }"
            >
              <span class="attachment-collection__file-icon" aria-hidden="true">
                <Paperclip :size="16" />
              </span>
              <div class="attachment-collection__file-copy">
                <strong>{{ item.filename }}</strong>
                <p>
                  <template v-if="item.senderName || item.senderEmail">
                    {{ item.senderName || item.senderEmail }}
                    <template v-if="item.senderName && item.senderEmail">
                      · {{ item.senderEmail }}
                    </template>
                    ·
                  </template>
                  {{ item.accountName }}
                </p>
                <p>{{ item.subject }}</p>
                <small>
                  {{
                    t("settings.attachments.history.downloadedAt", {
                      time: relativeTime(item.downloadedAt),
                    })
                  }}
                  · {{ t("settings.attachments.history.downloadCount", { count: item.downloadCount }) }}
                  · {{ fileSize(item.size) }}
                </small>
                <small v-if="!item.available">
                  {{ t("settings.attachments.history.unavailable") }}
                </small>
              </div>
              <button
                class="icon-button"
                type="button"
                :disabled="!item.available"
                :aria-label="t('settings.attachments.history.redownload', { name: item.filename })"
                :title="
                  item.available
                    ? t('settings.attachments.history.redownload', { name: item.filename })
                    : t('settings.attachments.history.unavailable')
                "
                @click="downloadSingle(item.attachmentId, item.filename, 'history')"
              >
                <Download :size="16" />
              </button>
            </article>
          </div>
        </section>
      </template>
    </div>
  </section>
</template>
