<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  CheckCircle2,
  CircleAlert,
  Download,
  FileText,
  LoaderCircle,
  Paperclip,
  RefreshCw,
  Search,
  X,
} from "lucide-vue-next";
import { api, ApiError } from "../api";
import { addToast, errorMessage } from "../workspace";
import { fileSize, relativeTime } from "../format";
import type {
  AttachmentCollectionFilter,
  AttachmentCollectionItem,
  AttachmentCollectionOptions,
  AttachmentCollectionResult,
} from "../types";

const { t } = useI18n();
const previewLimit = 200;

const options = ref<AttachmentCollectionOptions | null>(null);
const optionsLoading = ref(false);
const optionsError = ref("");
const filterText = ref("");
const selectedChannels = ref<string[]>([]);
const result = ref<AttachmentCollectionResult | null>(null);
const querying = ref(false);
const downloading = ref(false);
const error = ref("");

const accounts = computed(() => options.value?.accounts ?? []);
const previewItems = computed(() => result.value?.items.slice(0, previewLimit) ?? []);
const hasSources = computed(() => accounts.value.length > 0);
const busy = computed(() => querying.value || downloading.value || optionsLoading.value);
const archiveTooLarge = computed(() => {
  if (!result.value || !options.value) return false;
  return result.value.totalBytes > options.value.limits.maxArchiveBytes;
});
const archiveUnavailable = computed(
  () =>
    !hasSources.value ||
    Boolean(result.value && (result.value.totalCount === 0 || result.value.truncated)) ||
    archiveTooLarge.value,
);

function resetResult(): void {
  result.value = null;
  error.value = "";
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
  resetResult();
}

function clearChannels(): void {
  selectedChannels.value = [];
  resetResult();
}

function buildFilter(): AttachmentCollectionFilter {
  const filePatterns = filterText.value
    .split(/[\n,，;；]+/)
    .map((value) => value.trim())
    .filter(Boolean);
  return {
    ...(filePatterns.length ? { filePatterns } : {}),
    ...(selectedChannels.value.length ? { sourceChannels: selectedChannels.value } : {}),
  };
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

async function runQuery(): Promise<void> {
  if (busy.value || !hasSources.value) return;
  querying.value = true;
  error.value = "";
  try {
    result.value = await api.post<AttachmentCollectionResult>(
      "/api/v1/attachments/collection/query",
      buildFilter(),
    );
  } catch (cause) {
    result.value = null;
    error.value = collectionError(cause);
  } finally {
    querying.value = false;
  }
}

async function downloadArchive(): Promise<void> {
  if (busy.value || archiveUnavailable.value) return;
  downloading.value = true;
  error.value = "";
  try {
    const saved = await api.saveAttachmentCollection(buildFilter());
    if (saved) addToast(t("settings.attachments.toast.downloaded"), "success");
  } catch (cause) {
    error.value = collectionError(cause);
  } finally {
    downloading.value = false;
  }
}

async function downloadOne(item: AttachmentCollectionItem): Promise<void> {
  error.value = "";
  try {
    await api.saveAttachment(item.attachmentId, item.filename);
  } catch (cause) {
    error.value = collectionError(cause);
  }
}

onMounted(() => {
  void loadOptions();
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
      <span class="security-chip"><Paperclip :size="13" /> {{ t("settings.attachments.localOnly") }}</span>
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
      <p v-else-if="!hasSources" class="attachment-collection__empty">
        <FileText :size="20" />
        <span>{{ t("settings.attachments.noSources") }}</span>
      </p>

      <template v-else>
        <label class="ai-field attachment-collection__patterns">
          <span>{{ t("settings.attachments.patterns") }}</span>
          <textarea
            v-model="filterText"
            rows="2"
            maxlength="2000"
            spellcheck="false"
            autocomplete="off"
            :placeholder="t('settings.attachments.patternsPlaceholder')"
            :disabled="busy"
            @input="resetResult"
          ></textarea>
          <small>{{ t("settings.attachments.patternsNote") }}</small>
        </label>

        <fieldset class="attachment-collection__sources">
          <legend>{{ t("settings.attachments.sources") }}</legend>
          <div class="attachment-collection__source-summary">
            <span>
              {{
                selectedChannels.length
                  ? t("settings.attachments.selectedSources", { count: selectedChannels.length })
                  : t("settings.attachments.allSources")
              }}
            </span>
            <button
              v-if="selectedChannels.length"
              class="button button--quiet button--compact"
              type="button"
              @click="clearChannels"
            >
              <X :size="14" />
              {{ t("settings.attachments.clearSources") }}
            </button>
          </div>
          <p class="form-help">{{ t("settings.attachments.sourcesNote") }}</p>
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
                    {{ t("settings.attachments.attachmentCount", { count: account.attachmentCount }) }}
                  </small>
                </span>
              </label>
              <div v-if="account.folders.length" class="attachment-collection__folders">
                <label v-for="folder in account.folders" :key="folder.id" class="attachment-collection__folder">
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
        </fieldset>

        <footer class="ai-assistant-config__actions attachment-collection__actions">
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
            class="button button--primary"
            type="button"
            :disabled="busy || archiveUnavailable"
            @click="downloadArchive"
          >
            <LoaderCircle v-if="downloading" :size="16" class="spinning" />
            <Download v-else :size="16" />
            {{
              downloading
                ? t("settings.attachments.downloading")
                : t("settings.attachments.download")
            }}
          </button>
        </footer>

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
            <span>{{ t("settings.attachments.truncated", { limit: options?.limits.maxItems ?? 0 }) }}</span>
          </p>
          <p v-if="archiveTooLarge" class="attachment-collection__warning" role="alert">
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
          <div v-if="previewItems.length" class="attachment-collection__list">
            <article v-for="item in previewItems" :key="item.attachmentId">
              <span class="attachment-collection__file-icon" aria-hidden="true">
                <Paperclip :size="16" />
              </span>
              <div class="attachment-collection__file-copy">
                <strong>{{ item.filename }}</strong>
                <p>{{ item.accountName }} · {{ item.folderName }} · {{ item.subject }}</p>
                <small>{{ relativeTime(item.receivedAt) }} · {{ fileSize(item.size) }}</small>
              </div>
              <button
                class="icon-button"
                type="button"
                :aria-label="t('settings.attachments.downloadOne', { name: item.filename })"
                :title="t('settings.attachments.downloadOne', { name: item.filename })"
                @click="downloadOne(item)"
              >
                <Download :size="16" />
              </button>
            </article>
          </div>
        </div>
      </template>
    </div>
  </section>
</template>
