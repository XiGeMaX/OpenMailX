<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { animate } from "motion";
import {
  Archive,
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
  CircleAlert,
  Copy,
  FileText,
  Flag,
  HardDrive,
  Inbox,
  LoaderCircle,
  MailOpen,
  MoreHorizontal,
  Paperclip,
  PenLine,
  Reply,
  Search,
  Server,
  SlidersHorizontal,
  Sparkles,
  Star,
  Trash2,
  X,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import SwipeThreadRow from "./SwipeThreadRow.vue";
import UiSelect from "./UiSelect.vue";
import { aiAssistantReady, runAIAssistantAction } from "../ai";
import { api } from "../api";
import { mailDeleteMode, setMailDeleteMode } from "../mailPreferences";
import {
  addToast,
  errorMessage,
  isRemoteMailProvider,
  loadThreads,
  selectThread,
  state,
  updateThread,
} from "../workspace";
import { avatarTone, fileSize, formatList, fullDate, initials, relativeTime } from "../format";
import type {
  AIAssistantAction,
  Attachment,
  ComposeInitial,
  Thread,
  ThreadDetail,
} from "../types";

const { t, locale } = useI18n();
const emit = defineEmits<{
  compose: [];
  reply: [payload: ComposeInitial];
}>();
const searchInput = ref<HTMLInputElement>();
const reader = ref<HTMLElement>();
const downloadingAttachmentId = ref("");
const deleteTarget = ref<Thread | null>(null);
const deleteChoice = ref<"local" | "server">("local");
const rememberDeleteChoice = ref(false);
const deletingThread = ref(false);
const aiSummary = ref("");
const aiReaderError = ref("");
const aiReaderAction = ref<AIAssistantAction | "">("");
let searchTimer: number | undefined;
let readerAnimation: ReturnType<typeof animate> | undefined;

const accountById = computed(() => new Map(state.accounts.map((account) => [account.id, account])));
const directionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));
const connectionByAccount = computed(
  () => new Map(state.connections.map((connection) => [connection.accountId, connection])),
);
const folderById = computed(() => new Map(state.folders.map((folder) => [folder.id, folder])));
const selectedAccount = computed(() => (state.mailScope.accountId ? accountById.value.get(state.mailScope.accountId) : undefined));
const inboxScope = computed(
  () => state.mailScope.role === "inbox" && !state.mailScope.folderId,
);
const accountSwitchOptions = computed(() => [
  {
    value: "",
    label: t("mail.accountSwitcher.allAccounts"),
    description: t("mail.accountSwitcher.accountCount", {
      count: state.accounts.length,
    }),
  },
  ...state.accounts.map((account) => ({
    value: account.id,
    label: account.name,
    description: account.email,
  })),
]);
const title = computed(() => {
  if (!state.mailScope.accountId && !state.mailScope.folderId) {
    return folderLabel(state.mailScope.role || "inbox");
  }
  const folder = state.mailScope.folderId ? folderById.value.get(state.mailScope.folderId) : undefined;
  const role = folder?.role || "inbox";
  return selectedAccount.value
    ? `${selectedAccount.value.name} · ${folderLabel(role, true)}`
    : folderLabel(role);
});
const selected = computed(() => state.selectedThread);
const latestMessage = computed(() => selected.value?.messages[selected.value.messages.length - 1]);
const listCount = computed(() => state.threads.length);
const deleteTargetSupportsServer = computed(() =>
  deleteTarget.value ? supportsServerDelete(deleteTarget.value) : false,
);
const deleteConfirmLabel = computed(() => {
  if (deletingThread.value) return t("mail.delete.deleting");
  return deleteChoice.value === "server" ? t("mail.delete.serverTitle") : t("mail.delete.localTitle");
});
const aiReady = computed(() => aiAssistantReady());

function folderLabel(role: string, accountScoped = false): string {
  const keys: Record<string, string> = {
    inbox: accountScoped ? "folders.accountInbox" : "folders.inbox",
    sent: "folders.sent",
    drafts: "folders.drafts",
    archive: "folders.archive",
    trash: "folders.trash",
    junk: "folders.junk",
  };
  return t(keys[role] ?? "nav.mail");
}

function focusSearch(): void {
  nextTick(() => {
    searchInput.value?.focus();
    searchInput.value?.select();
  });
}

function clearSearch(): void {
  state.searchQuery = "";
  searchInput.value?.focus();
}

watch(
  () => state.searchQuery,
  () => {
    window.clearTimeout(searchTimer);
    searchTimer = window.setTimeout(() => void loadThreads(), 180);
  },
);

watch(
  () => state.mailScope.view,
  () => void loadThreads(),
);

watch(
  () => state.selectedThread?.thread.id,
  async () => {
    aiSummary.value = "";
    aiReaderError.value = "";
    aiReaderAction.value = "";
    if (!reader.value || !state.selectedThread) return;
    readerAnimation?.stop();
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    readerAnimation = animate(
      reader.value,
      reduceMotion
        ? { opacity: [0, 1] }
        : {
            opacity: [0, 1],
            transform: [
              `translate3d(${26 * directionMultiplier.value}px, 0, 0)`,
              "translate3d(0px, 0, 0)",
            ],
          },
      { type: "spring", bounce: 0, duration: 0.36 },
    );
    reader.value.scrollTop = 0;
  },
);

function selectedThreadAIText(): string {
  if (!state.selectedThread) return "";
  return state.selectedThread.messages
    .map((message) => {
      const from = message.from.name
        ? `${message.from.name} <${message.from.address}>`
        : message.from.address;
      return `${t("mail.ai.from")}: ${from}\n${t("mail.ai.date")}: ${message.receivedAt}\n${message.body}`;
    })
    .join("\n\n---\n\n");
}

async function summarizeThread(): Promise<void> {
  if (!state.selectedThread || aiReaderAction.value) return;
  aiReaderAction.value = "summarize";
  aiReaderError.value = "";
  aiSummary.value = "";
  try {
    const result = await runAIAssistantAction({
      action: "summarize",
      subject: state.selectedThread.thread.subject,
      content: selectedThreadAIText(),
    });
    aiSummary.value = result.content;
  } catch (error) {
    aiReaderError.value = errorMessage(error);
  } finally {
    aiReaderAction.value = "";
  }
}

async function draftAIReply(): Promise<void> {
  const thread = state.selectedThread;
  const message = latestMessage.value;
  if (!thread || !message || aiReaderAction.value) return;
  aiReaderAction.value = "draft_reply";
  aiReaderError.value = "";
  try {
    const result = await runAIAssistantAction({
      action: "draft_reply",
      subject: thread.thread.subject,
      content: selectedThreadAIText(),
    });
    emit("reply", {
      accountId: message.accountId,
      to: message.from.address,
      subject: /^re:/i.test(message.subject) ? message.subject : `Re: ${message.subject}`,
      threadId: message.threadId,
      body: result.content,
    });
  } catch (error) {
    aiReaderError.value = errorMessage(error);
  } finally {
    aiReaderAction.value = "";
  }
}

async function copyAISummary(): Promise<void> {
  if (!aiSummary.value) return;
  try {
    await navigator.clipboard.writeText(aiSummary.value);
    addToast(t("actions.copied"), "success");
  } catch {
    addToast(t("settings.access.toast.clipboardUnavailable"), "danger");
  }
}

function closeAISummary(): void {
  aiSummary.value = "";
  aiReaderError.value = "";
}

function viewFilter(view: string): void {
  state.mailScope.view = state.mailScope.view === view ? "" : view;
}

async function switchInboxAccount(accountId: string): Promise<void> {
  state.mailScope.accountId = accountId;
  state.mailScope.folderId = "";
  state.mailScope.role = "inbox";
  state.mailScope.view = "";
  state.selectedThreadId = "";
  state.selectedThread = null;
  await loadThreads();
}

function senderName(thread: Thread): string {
  return thread.participants[0]?.name || thread.participants[0]?.address || t("mail.unknownSender");
}

function supportsServerDelete(thread: Thread): boolean {
  const account = accountById.value.get(thread.accountId);
  if (!account || !isRemoteMailProvider(account.provider)) return false;
  return connectionByAccount.value.get(account.id)?.enabled === true;
}

function folderForThread(thread: Thread, role: string): string | undefined {
  return state.folders.find((folder) => folder.accountId === thread.accountId && folder.role === role)?.id;
}

async function moveThread(thread: Thread, role: string, label: string): Promise<void> {
  const destination = folderForThread(thread, role);
  if (!destination) {
    addToast(t("mail.toast.folderMissing"), "danger");
    return;
  }
  const previousFolder = thread.folderId;
  const updated = await updateThread(thread.id, { folderId: destination });
  if (!updated) return;
  state.threads = state.threads.filter((item) => item.id !== thread.id);
  if (state.selectedThreadId === thread.id) {
    state.selectedThreadId = "";
    state.selectedThread = null;
  }
  addToast(t("mail.toast.moved", { action: label, subject: thread.subject }), "success", t("actions.undo"), async () => {
    await updateThread(thread.id, { folderId: previousFolder });
    await loadThreads();
  });
}

function requestDelete(thread: Thread): void {
  if (deletingThread.value) return;
  if (mailDeleteMode.value === "local") {
    void deleteThread(thread, "local");
    return;
  }
  if (mailDeleteMode.value === "server" && supportsServerDelete(thread)) {
    void deleteThread(thread, "server");
    return;
  }
  deleteChoice.value = mailDeleteMode.value === "server" && supportsServerDelete(thread) ? "server" : "local";
  rememberDeleteChoice.value = false;
  deleteTarget.value = thread;
}

function closeDeleteDialog(): void {
  if (deletingThread.value) return;
  deleteTarget.value = null;
}

async function confirmDelete(): Promise<void> {
  const target = deleteTarget.value;
  if (!target || deletingThread.value) return;
  deletingThread.value = true;
  try {
    const deleted = await deleteThread(target, deleteChoice.value);
    if (!deleted) return;
    if (rememberDeleteChoice.value) setMailDeleteMode(deleteChoice.value);
    deleteTarget.value = null;
  } finally {
    deletingThread.value = false;
  }
}

async function deleteThread(thread: Thread, choice: "local" | "server"): Promise<boolean> {
  const destination = folderForThread(thread, "trash");
  if (!destination) {
    addToast(t("mail.toast.trashMissing"), "danger");
    return false;
  }
  const previousFolder = thread.folderId;
  const syncToServer = choice === "server";
  const updated = await updateThread(thread.id, { folderId: destination, syncToServer });
  if (!updated) return false;
  state.threads = state.threads.filter((item) => item.id !== thread.id);
  if (state.selectedThreadId === thread.id) {
    state.selectedThreadId = "";
    state.selectedThread = null;
  }
  const message =
    choice === "server"
      ? t("mail.toast.deletedServer", { subject: thread.subject })
      : t("mail.toast.deletedLocal", { subject: thread.subject });
  addToast(message, "success", t("actions.undo"), async () => {
    const restored = await updateThread(thread.id, {
      folderId: previousFolder,
      syncToServer,
    });
    if (restored) await loadThreads();
  });
  return true;
}

async function toggleFlag(thread: Thread = selected.value?.thread ?? state.threads[0]): Promise<void> {
  if (!thread) return;
  const next = !thread.isFlagged;
  const result = await updateThread(thread.id, { isFlagged: next });
  if (result) addToast(next ? t("mail.toast.flagged") : t("mail.toast.unflagged"), "neutral");
}

function reply(): void {
  const message = latestMessage.value;
  if (!message) return;
  const formatParticipant = (participant: { name: string; address: string }) =>
    participant.name && participant.name !== participant.address
      ? `${participant.name} <${participant.address}>`
      : participant.address;
  if (message.isDraft) {
    emit("reply", {
      accountId: message.accountId,
      to: message.to.map(formatParticipant).join(", "),
      cc: message.cc?.map(formatParticipant).join(", ") ?? "",
      subject: message.subject,
      body: message.body,
      bodyHtml: message.bodyHtml,
      threadId: message.threadId,
      draftId: message.id,
      attachments: message.attachments,
    });
    return;
  }
  emit("reply", {
    accountId: message.accountId,
    to: message.from.address,
    subject: /^re:/i.test(message.subject) ? message.subject : `Re: ${message.subject}`,
    threadId: message.threadId,
    body: `\n\n${t("mail.replyAttribution", {
      author: message.from.name,
      date: fullDate(message.receivedAt),
    })}\n${message.body
      .split("\n")
      .map((line) => `> ${line}`)
      .join("\n")}`,
  });
}

function nextThread(direction: 1 | -1): void {
  if (!state.threads.length) return;
  const index = state.threads.findIndex((thread) => thread.id === state.selectedThreadId);
  const nextIndex = Math.min(state.threads.length - 1, Math.max(0, index + direction));
  const target = state.threads[nextIndex];
  if (target && target.id !== state.selectedThreadId) void selectThread(target.id);
}

function attachmentType(attachment: Attachment): string {
  const mime = attachment.mimeType || "";
  if (mime === "application/pdf") return "PDF";
  if (mime.startsWith("image/")) return mime.slice(6).split("+")[0].toUpperCase();
  if (mime.startsWith("audio/")) return `${mime.slice(6).split(";")[0].toUpperCase()} ${t("mail.attachment.audio")}`;
  if (mime.startsWith("video/")) return `${mime.slice(6).split(";")[0].toUpperCase()} ${t("mail.attachment.video")}`;
  const extension = attachment.filename.split(".").pop();
  return extension && extension !== attachment.filename ? extension.toUpperCase() : mime || t("mail.attachment.file");
}

async function downloadAttachment(attachment: Attachment): Promise<void> {
  if (downloadingAttachmentId.value) return;
  downloadingAttachmentId.value = attachment.id;
  try {
    await api.download(
      `/api/v1/attachments/${encodeURIComponent(attachment.id)}/download`,
      attachment.filename,
    );
    addToast(t("mail.toast.downloaded", { name: attachment.filename }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    downloadingAttachmentId.value = "";
  }
}

function onReaderKey(event: KeyboardEvent): void {
  const target = event.target as HTMLElement | null;
  if (target?.matches("input, textarea, select, [contenteditable=true]")) return;
  if (event.key.toLowerCase() === "j") nextThread(1);
  if (event.key.toLowerCase() === "k") nextThread(-1);
  if (event.key.toLowerCase() === "e" && selected.value) {
    void moveThread(selected.value.thread, "archive", t("actions.archive"));
  }
  if (event.key.toLowerCase() === "s" && selected.value) void toggleFlag();
}

onMounted(() => {
  window.addEventListener("openmailx-focus-search", focusSearch);
  window.addEventListener("keydown", onReaderKey);
});
onBeforeUnmount(() => {
  window.removeEventListener("openmailx-focus-search", focusSearch);
  window.removeEventListener("keydown", onReaderKey);
  window.clearTimeout(searchTimer);
  readerAnimation?.stop();
});
</script>

<template>
  <div class="mail-workspace" :class="{ 'has-detail': state.selectedThreadId }">
    <section class="thread-pane" :aria-label="t('mail.listLabel')">
      <header class="pane-toolbar">
        <div class="pane-toolbar__title">
          <p class="eyebrow">{{ t("mail.currentView") }}</p>
          <h1>{{ title }}</h1>
        </div>
        <div class="pane-toolbar__actions">
          <button class="icon-button mobile-compose-button" type="button" :aria-label="t('actions.compose')" @click="emit('compose')">
            <PenLine :size="18" />
          </button>
          <button
            class="icon-button"
            :class="{ 'is-active': state.mailScope.view === 'unread' }"
            type="button"
            :aria-label="t('mail.filters.unread')"
            :title="t('mail.filters.unread')"
            @click="viewFilter('unread')"
          >
            <MailOpen :size="17" />
          </button>
          <button
            class="icon-button"
            :class="{ 'is-active': state.mailScope.view === 'flagged' }"
            type="button"
            :aria-label="t('mail.filters.flagged')"
            :title="t('mail.filters.flagged')"
            @click="viewFilter('flagged')"
          >
            <Flag :size="17" />
          </button>
          <button
            class="icon-button"
            :class="{ 'is-active': state.mailScope.view === 'attachments' }"
            type="button"
            :aria-label="t('mail.filters.attachments')"
            :title="t('mail.filters.attachments')"
            @click="viewFilter('attachments')"
          >
            <Paperclip :size="17" />
          </button>
        </div>
      </header>

      <div v-if="inboxScope" class="mail-account-switcher">
        <span>{{ t("mail.accountSwitcher.label") }}</span>
        <UiSelect
          :model-value="state.mailScope.accountId"
          :options="accountSwitchOptions"
          :aria-label="t('mail.accountSwitcher.label')"
          @change="switchInboxAccount"
        />
      </div>

      <div class="search-shell">
        <Search :size="17" />
        <input
          ref="searchInput"
          v-model="state.searchQuery"
          type="search"
          :placeholder="t('mail.searchPlaceholder')"
          :aria-label="t('mail.searchLabel')"
          autocomplete="off"
        />
        <button v-if="state.searchQuery" class="search-clear" type="button" :aria-label="t('mail.clearSearch')" @click="clearSearch">
          <X :size="14" />
        </button>
        <kbd v-else>⌘ K</kbd>
      </div>

      <div class="list-context-row">
        <span>{{ state.threadsLoading ? t("mail.refreshing") : t("mail.threadCount", { count: listCount }) }}</span>
        <button type="button" @click="state.mailScope.view = ''; loadThreads()">
          {{ state.mailScope.view ? t("mail.clearFilters") : t("mail.newestFirst") }}
          <ChevronDown v-if="!state.mailScope.view" :size="13" />
        </button>
      </div>

      <div class="thread-list" aria-live="polite" :aria-busy="state.threadsLoading">
        <template v-if="state.threadsLoading && !state.threads.length">
          <div v-for="index in 6" :key="index" class="thread-skeleton">
            <span></span><div><i></i><i></i><i></i></div>
          </div>
        </template>
        <div v-else-if="!state.threads.length" class="list-empty">
          <span class="list-empty__mark"><Inbox :size="24" /></span>
          <h2>{{ state.searchQuery ? t("mail.noSearchTitle") : t("mail.emptyTitle") }}</h2>
          <p>{{ state.searchQuery ? t("mail.noSearchBody") : t("mail.emptyBody") }}</p>
        </div>
        <SwipeThreadRow
          v-for="thread in state.threads"
          :key="thread.id"
          :thread="thread"
          :selected="thread.id === state.selectedThreadId"
          :account-name="accountById.get(thread.accountId)?.name ?? ''"
          :account-color="accountById.get(thread.accountId)?.accent ?? '#2563d9'"
          @select="selectThread(thread.id)"
          @archive="moveThread(thread, 'archive', t('actions.archive'))"
          @flag="toggleFlag(thread)"
        />
        <button v-if="state.nextCursor" class="load-more" type="button" @click="loadThreads(true)">{{ t("mail.loadOlder") }}</button>
      </div>
    </section>

    <section class="reader-pane" :aria-label="t('mail.readerLabel')">
      <button class="mobile-reader-back" type="button" @click="state.selectedThreadId = ''; state.selectedThread = null">
        <ArrowLeft class="directional-icon" :size="18" /> {{ t("mail.backToList") }}
      </button>

      <template v-if="state.selectedThread">
        <header class="reader-toolbar">
          <div class="reader-toolbar__group">
            <button class="icon-button icon-button--labeled" type="button" @click="moveThread(state.selectedThread.thread, 'archive', t('actions.archive'))">
              <Archive :size="17" /><span>{{ t("actions.archive") }}</span>
            </button>
            <button
              class="icon-button icon-button--labeled"
              type="button"
              :disabled="deletingThread"
              @click="requestDelete(state.selectedThread.thread)"
            >
              <Trash2 :size="17" /><span>{{ t("actions.delete") }}</span>
            </button>
            <button
              class="icon-button icon-button--labeled"
              :class="{ 'is-active': state.selectedThread.thread.isFlagged }"
              type="button"
              @click="toggleFlag(state.selectedThread.thread)"
            >
              <Star :size="17" :fill="state.selectedThread.thread.isFlagged ? 'currentColor' : 'none'" /><span>{{ t("actions.flag") }}</span>
            </button>
          </div>
          <div class="reader-toolbar__group">
            <button class="icon-button" type="button" :aria-label="t('mail.previous')" @click="nextThread(-1)"><ArrowLeft class="directional-icon" :size="17" /></button>
            <button class="icon-button" type="button" :aria-label="t('mail.next')" @click="nextThread(1)"><ArrowRight class="directional-icon" :size="17" /></button>
            <button class="icon-button" type="button" :aria-label="t('actions.more')"><MoreHorizontal :size="18" /></button>
          </div>
        </header>

        <div ref="reader" class="reader-scroll">
          <div class="reader-heading">
            <div class="reader-subject-row">
              <h2>{{ state.selectedThread.thread.subject }}</h2>
              <span class="reader-account-pill">
                <i :style="{ background: accountById.get(state.selectedThread.thread.accountId)?.accent }"></i>
                {{ accountById.get(state.selectedThread.thread.accountId)?.name }}
              </span>
            </div>
            <div class="reader-participants">
              <div class="participant-stack">
                <span
                  v-for="participant in state.selectedThread.thread.participants.slice(0, 3)"
                  :key="participant.address"
                  class="thread-avatar thread-avatar--small"
                  :class="`avatar-tone--${avatarTone(participant.name || participant.address)}`"
                >
                  {{ initials(participant.name || participant.address) }}
                </span>
              </div>
              <div>
                <strong>{{ formatList(state.selectedThread.thread.participants.map((item) => item.name || item.address)) }}</strong>
                <p>{{ fullDate(latestMessage?.receivedAt || state.selectedThread.thread.contentAt) }}</p>
              </div>
              <span v-if="!state.selectedThread.thread.isRead" class="new-badge">{{ t("mail.newBadge") }}</span>
            </div>
          </div>

          <section v-if="aiReady" class="reader-ai" aria-live="polite">
            <div class="reader-ai__bar">
              <span class="reader-ai__label"><Sparkles :size="15" /> {{ t("mail.ai.title") }}</span>
              <div class="reader-ai__actions">
                <button
                  type="button"
                  :disabled="Boolean(aiReaderAction)"
                  @click="summarizeThread"
                >
                  <LoaderCircle v-if="aiReaderAction === 'summarize'" class="spinning" :size="14" />
                  <Sparkles v-else :size="14" />
                  {{ aiReaderAction === "summarize" ? t("mail.ai.summarizing") : t("mail.ai.summarize") }}
                </button>
                <button
                  type="button"
                  :disabled="Boolean(aiReaderAction)"
                  @click="draftAIReply"
                >
                  <LoaderCircle v-if="aiReaderAction === 'draft_reply'" class="spinning" :size="14" />
                  <PenLine v-else :size="14" />
                  {{ aiReaderAction === "draft_reply" ? t("mail.ai.drafting") : t("mail.ai.draftReply") }}
                </button>
              </div>
            </div>
            <div
              v-if="aiSummary || aiReaderAction === 'summarize'"
              class="reader-ai__result"
              role="region"
              :aria-label="t('mail.ai.summaryTitle')"
            >
              <header>
                <span><Sparkles :size="13" /> {{ t("mail.ai.summaryTitle") }}</span>
                <div v-if="aiSummary">
                  <button type="button" :aria-label="t('mail.ai.copySummary')" :title="t('mail.ai.copySummary')" @click="copyAISummary">
                    <Copy :size="14" />
                  </button>
                  <button type="button" :aria-label="t('actions.close')" :title="t('actions.close')" @click="closeAISummary">
                    <X :size="14" />
                  </button>
                </div>
              </header>
              <div v-if="aiReaderAction === 'summarize'" class="reader-ai__loading" aria-hidden="true">
                <i></i><i></i><i></i>
              </div>
              <p v-else>{{ aiSummary }}</p>
            </div>
            <p v-if="aiReaderError" class="reader-ai__error" role="alert">
              <CircleAlert :size="14" />
              {{ aiReaderError }}
            </p>
          </section>

          <div class="message-stack">
            <article v-for="message in state.selectedThread.messages" :key="message.id" class="message-card">
              <header class="message-card__meta">
                <span class="thread-avatar" :class="`avatar-tone--${avatarTone(message.from.name || message.from.address)}`">
                  {{ initials(message.from.name || message.from.address) }}
                </span>
                <div>
                  <p><strong>{{ message.from.name || message.from.address }}</strong><span>&lt;{{ message.from.address }}&gt;</span></p>
                  <small>{{ t("mail.sentTo", { recipients: formatList(message.to.map((item) => item.name || item.address)) }) }}</small>
                </div>
                <time>{{ relativeTime(message.receivedAt) }}</time>
              </header>
              <div class="message-body" :class="{ 'message-body--rich': message.bodyHtml }">
                <div v-if="message.bodyHtml" class="message-rich" v-html="message.bodyHtml"></div>
                <template v-else>
                  <p v-for="(paragraph, index) in message.body.split(/\n{2,}/)" :key="index">{{ paragraph }}</p>
                </template>
              </div>
              <footer v-if="message.attachments?.length" class="attachment-row">
                <button
                  v-for="attachment in message.attachments"
                  :key="attachment.id"
                  class="attachment-card"
                  type="button"
                  :disabled="downloadingAttachmentId === attachment.id"
                  :aria-label="t('mail.downloadAttachment', { name: attachment.filename })"
                  @click="downloadAttachment(attachment)"
                >
                  <span class="attachment-card__icon"><FileText :size="19" /></span>
                  <span>
                    <strong>{{ attachment.filename }}</strong>
                    <small>
                      {{ downloadingAttachmentId === attachment.id ? t("mail.downloading") : `${fileSize(attachment.size)} · ${attachmentType(attachment)}` }}
                    </small>
                  </span>
                </button>
              </footer>
            </article>
          </div>

          <div class="reply-dock">
            <button class="reply-button" type="button" @click="reply">
              <PenLine v-if="latestMessage?.isDraft" :size="17" />
              <Reply v-else class="directional-icon" :size="17" />
              <span>{{ latestMessage?.isDraft ? t("mail.editDraft") : t("mail.replyTo", { name: latestMessage?.from.name }) }}</span><kbd>R</kbd>
            </button>
            <button class="icon-button" type="button" :aria-label="t('mail.replyAll')"><Reply class="directional-icon directional-icon--flipped" :size="17" /></button>
            <button class="icon-button" type="button" :aria-label="t('actions.forward')"><ArrowRight class="directional-icon" :size="17" /></button>
          </div>
        </div>
      </template>

      <div v-else class="reader-empty">
        <div class="reader-empty__art" aria-hidden="true">
          <span class="letter letter--back"></span>
          <span class="letter letter--middle"></span>
          <span class="letter letter--front"><MailOpen :size="28" /></span>
          <span class="reader-spark reader-spark--one"></span>
          <span class="reader-spark reader-spark--two"></span>
        </div>
        <h2>{{ t("mail.selectTitle") }}</h2>
        <p>{{ t("mail.selectBody") }}</p>
        <div class="shortcut-row">
          <span><kbd>J</kbd><kbd>K</kbd> {{ t("mail.shortcuts.browse") }}</span>
          <span><kbd>E</kbd> {{ t("actions.archive") }}</span>
          <span><kbd>S</kbd> {{ t("actions.flag") }}</span>
          <span><kbd>C</kbd> {{ t("actions.compose") }}</span>
        </div>
      </div>
    </section>

    <ModalShell
      v-if="deleteTarget"
      :title="t('mail.delete.title')"
      :eyebrow="t('mail.delete.eyebrow')"
      size="small"
      @close="closeDeleteDialog"
    >
      <div class="delete-dialog">
        <div class="delete-dialog__intro">
          <span class="delete-dialog__icon"><Trash2 :size="20" /></span>
          <div>
            <strong>{{ deleteTarget.subject || t("common.noSubject") }}</strong>
            <p>{{ t("mail.delete.intro") }}</p>
          </div>
        </div>

        <div class="delete-choice-grid" role="radiogroup" :aria-label="t('mail.delete.scope')">
          <button
            class="delete-choice"
            :class="{ 'is-selected': deleteChoice === 'local' }"
            type="button"
            role="radio"
            :aria-checked="deleteChoice === 'local'"
            :disabled="deletingThread"
            @click="deleteChoice = 'local'"
          >
            <span class="delete-choice__icon"><HardDrive :size="19" /></span>
            <span class="delete-choice__copy">
              <strong>{{ t("mail.delete.localTitle") }}</strong>
              <small>{{ t("mail.delete.localNote") }}</small>
            </span>
            <span v-if="deleteChoice === 'local'" class="delete-choice__check"><Check :size="13" /></span>
          </button>
          <button
            class="delete-choice"
            :class="{ 'is-selected': deleteChoice === 'server' }"
            type="button"
            role="radio"
            :aria-checked="deleteChoice === 'server'"
            :disabled="deletingThread || !deleteTargetSupportsServer"
            @click="deleteChoice = 'server'"
          >
            <span class="delete-choice__icon"><Server :size="19" /></span>
            <span class="delete-choice__copy">
              <strong>{{ t("mail.delete.serverTitle") }}</strong>
              <small v-if="deleteTargetSupportsServer">{{ t("mail.delete.serverNote") }}</small>
              <small v-else>{{ t("mail.delete.serverUnavailable") }}</small>
            </span>
            <span v-if="deleteChoice === 'server'" class="delete-choice__check"><Check :size="13" /></span>
          </button>
        </div>

        <label class="delete-remember">
          <input v-model="rememberDeleteChoice" type="checkbox" :disabled="deletingThread" />
          <span class="delete-remember__check">
            <Check v-if="rememberDeleteChoice" :size="13" />
          </span>
          <span>
            <strong>{{ t("mail.delete.rememberTitle") }}</strong>
            <small>{{ t("mail.delete.rememberNote") }}</small>
          </span>
        </label>
      </div>

      <template #footer>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" :disabled="deletingThread" @click="closeDeleteDialog">
            {{ t("actions.cancel") }}
          </button>
          <button class="button button--danger-solid" type="button" :disabled="deletingThread" @click="confirmDelete">
            <LoaderCircle v-if="deletingThread" class="spinning" :size="16" />
            <Trash2 v-else :size="16" />
            {{ deleteConfirmLabel }}
          </button>
        </div>
      </template>
    </ModalShell>
  </div>
</template>
