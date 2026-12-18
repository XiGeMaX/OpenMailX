<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { animate } from "motion";
import {
  Archive,
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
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
  Star,
  Trash2,
  X,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import SwipeThreadRow from "./SwipeThreadRow.vue";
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
import { avatarTone, fileSize, fullDate, initials, relativeTime } from "../format";
import type { Attachment, Thread, ThreadDetail } from "../types";

const emit = defineEmits<{
  compose: [];
  reply: [payload: { to: string; subject: string; threadId?: string; body?: string }];
}>();
const searchInput = ref<HTMLInputElement>();
const reader = ref<HTMLElement>();
const downloadingAttachmentId = ref("");
const deleteTarget = ref<Thread | null>(null);
const deleteChoice = ref<"local" | "server">("local");
const rememberDeleteChoice = ref(false);
const deletingThread = ref(false);
let searchTimer: number | undefined;
let readerAnimation: ReturnType<typeof animate> | undefined;

const accountById = computed(() => new Map(state.accounts.map((account) => [account.id, account])));
const connectionByAccount = computed(
  () => new Map(state.connections.map((connection) => [connection.accountId, connection])),
);
const folderById = computed(() => new Map(state.folders.map((folder) => [folder.id, folder])));
const selectedAccount = computed(() => (state.mailScope.accountId ? accountById.value.get(state.mailScope.accountId) : undefined));
const title = computed(() => {
  if (!state.mailScope.accountId && !state.mailScope.folderId) {
    return folderLabel(state.mailScope.role || "inbox");
  }
  const folder = state.mailScope.folderId ? folderById.value.get(state.mailScope.folderId) : undefined;
  const role = folder?.role || "inbox";
  return selectedAccount.value ? `${selectedAccount.value.name} · ${folderLabel(role)}` : folderLabel(role);
});
const selected = computed(() => state.selectedThread);
const latestMessage = computed(() => selected.value?.messages[selected.value.messages.length - 1]);
const listCount = computed(() => state.threads.length);
const deleteTargetSupportsServer = computed(() =>
  deleteTarget.value ? supportsServerDelete(deleteTarget.value) : false,
);
const deleteConfirmLabel = computed(() => {
  if (deletingThread.value) return "正在删除…";
  return deleteChoice.value === "server" ? "服务器端删除" : "仅本地删除";
});

function folderLabel(role: string): string {
  const labels: Record<string, string> = {
    inbox: "统一收件箱",
    sent: "已发送",
    drafts: "草稿",
    archive: "归档",
    trash: "废纸篓",
    junk: "垃圾邮件",
  };
  return labels[role] ?? "邮件";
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
    if (!reader.value || !state.selectedThread) return;
    readerAnimation?.stop();
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    readerAnimation = animate(
      reader.value,
      reduceMotion
        ? { opacity: [0, 1] }
        : { opacity: [0, 1], transform: ["translate3d(26px, 0, 0)", "translate3d(0px, 0, 0)"] },
      { type: "spring", bounce: 0, duration: 0.36 },
    );
    reader.value.scrollTop = 0;
  },
);

function viewFilter(view: string): void {
  state.mailScope.view = state.mailScope.view === view ? "" : view;
}

function senderName(thread: Thread): string {
  return thread.participants[0]?.name || thread.participants[0]?.address || "未知发件人";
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
    addToast("找不到目标文件夹。", "danger");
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
  addToast(`已${label}“${thread.subject}”`, "success", "撤销", async () => {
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
    addToast("找不到废纸篓。", "danger");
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
      ? `已删除“${thread.subject}”，正在同步到服务器`
      : `已仅在本机删除“${thread.subject}”`;
  addToast(message, "success", "撤销", async () => {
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
  if (result) addToast(next ? "已标记邮件" : "已取消标记", "neutral");
}

function reply(): void {
  const message = latestMessage.value;
  if (!message) return;
  emit("reply", {
    to: message.from.address,
    subject: message.subject.startsWith("Re:") ? message.subject : `Re: ${message.subject}`,
    threadId: message.threadId,
    body: `\n\n—— ${message.from.name} 在 ${fullDate(message.receivedAt)} 写道 ——\n${message.body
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
  if (mime.startsWith("audio/")) return `${mime.slice(6).split(";")[0].toUpperCase()} AUDIO`;
  if (mime.startsWith("video/")) return `${mime.slice(6).split(";")[0].toUpperCase()} VIDEO`;
  const extension = attachment.filename.split(".").pop();
  return extension && extension !== attachment.filename ? extension.toUpperCase() : mime || "FILE";
}

async function downloadAttachment(attachment: Attachment): Promise<void> {
  if (downloadingAttachmentId.value) return;
  downloadingAttachmentId.value = attachment.id;
  try {
    await api.download(
      `/api/v1/attachments/${encodeURIComponent(attachment.id)}/download`,
      attachment.filename,
    );
    addToast(`已下载“${attachment.filename}”。`, "success");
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
    void moveThread(selected.value.thread, "archive", "归档");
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
    <section class="thread-pane" aria-label="邮件列表">
      <header class="pane-toolbar">
        <div class="pane-toolbar__title">
          <p class="eyebrow">CURRENT VIEW</p>
          <h1>{{ title }}</h1>
        </div>
        <div class="pane-toolbar__actions">
          <button class="icon-button mobile-compose-button" type="button" aria-label="写信" @click="emit('compose')">
            <PenLine :size="18" />
          </button>
          <button
            class="icon-button"
            :class="{ 'is-active': state.mailScope.view === 'unread' }"
            type="button"
            aria-label="只看未读"
            title="只看未读"
            @click="viewFilter('unread')"
          >
            <MailOpen :size="17" />
          </button>
          <button
            class="icon-button"
            :class="{ 'is-active': state.mailScope.view === 'flagged' }"
            type="button"
            aria-label="只看已标记"
            title="只看已标记"
            @click="viewFilter('flagged')"
          >
            <Flag :size="17" />
          </button>
          <button
            class="icon-button"
            :class="{ 'is-active': state.mailScope.view === 'attachments' }"
            type="button"
            aria-label="只看附件"
            title="只看附件"
            @click="viewFilter('attachments')"
          >
            <Paperclip :size="17" />
          </button>
        </div>
      </header>

      <div class="search-shell">
        <Search :size="17" />
        <input
          ref="searchInput"
          v-model="state.searchQuery"
          type="search"
          placeholder="搜索邮件、联系人或命令"
          aria-label="搜索邮件"
          autocomplete="off"
        />
        <button v-if="state.searchQuery" class="search-clear" type="button" aria-label="清除搜索" @click="clearSearch">
          <X :size="14" />
        </button>
        <kbd v-else>⌘ K</kbd>
      </div>

      <div class="list-context-row">
        <span>{{ state.threadsLoading ? "正在刷新…" : `${listCount} 个会话` }}</span>
        <button type="button" @click="state.mailScope.view = ''; loadThreads()">
          {{ state.mailScope.view ? "清除筛选" : "最新优先" }}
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
          <h2>{{ state.searchQuery ? "没有匹配的邮件" : "这里很安静" }}</h2>
          <p>{{ state.searchQuery ? "试试更短的关键词，或清除当前筛选。" : "新邮件到达后会出现在这里。" }}</p>
        </div>
        <SwipeThreadRow
          v-for="thread in state.threads"
          :key="thread.id"
          :thread="thread"
          :selected="thread.id === state.selectedThreadId"
          :account-name="accountById.get(thread.accountId)?.name ?? ''"
          :account-color="accountById.get(thread.accountId)?.accent ?? '#2563d9'"
          @select="selectThread(thread.id)"
          @archive="moveThread(thread, 'archive', '归档')"
          @flag="toggleFlag(thread)"
        />
        <button v-if="state.nextCursor" class="load-more" type="button" @click="loadThreads(true)">加载更早的邮件</button>
      </div>
    </section>

    <section class="reader-pane" aria-label="阅读邮件">
      <button class="mobile-reader-back" type="button" @click="state.selectedThreadId = ''; state.selectedThread = null">
        <ArrowLeft :size="18" /> 返回邮件列表
      </button>

      <template v-if="state.selectedThread">
        <header class="reader-toolbar">
          <div class="reader-toolbar__group">
            <button class="icon-button icon-button--labeled" type="button" @click="moveThread(state.selectedThread.thread, 'archive', '归档')">
              <Archive :size="17" /><span>归档</span>
            </button>
            <button
              class="icon-button icon-button--labeled"
              type="button"
              :disabled="deletingThread"
              @click="requestDelete(state.selectedThread.thread)"
            >
              <Trash2 :size="17" /><span>删除</span>
            </button>
            <button
              class="icon-button icon-button--labeled"
              :class="{ 'is-active': state.selectedThread.thread.isFlagged }"
              type="button"
              @click="toggleFlag(state.selectedThread.thread)"
            >
              <Star :size="17" :fill="state.selectedThread.thread.isFlagged ? 'currentColor' : 'none'" /><span>标记</span>
            </button>
          </div>
          <div class="reader-toolbar__group">
            <button class="icon-button" type="button" aria-label="上一封" @click="nextThread(-1)"><ArrowLeft :size="17" /></button>
            <button class="icon-button" type="button" aria-label="下一封" @click="nextThread(1)"><ArrowRight :size="17" /></button>
            <button class="icon-button" type="button" aria-label="更多"><MoreHorizontal :size="18" /></button>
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
                <strong>{{ state.selectedThread.thread.participants.map((item) => item.name || item.address).join("、") }}</strong>
                <p>{{ fullDate(latestMessage?.receivedAt || state.selectedThread.thread.contentAt) }}</p>
              </div>
              <span v-if="!state.selectedThread.thread.isRead" class="new-badge">新</span>
            </div>
          </div>

          <div class="message-stack">
            <article v-for="message in state.selectedThread.messages" :key="message.id" class="message-card">
              <header class="message-card__meta">
                <span class="thread-avatar" :class="`avatar-tone--${avatarTone(message.from.name || message.from.address)}`">
                  {{ initials(message.from.name || message.from.address) }}
                </span>
                <div>
                  <p><strong>{{ message.from.name || message.from.address }}</strong><span>&lt;{{ message.from.address }}&gt;</span></p>
                  <small>发送至 {{ message.to.map((item) => item.name || item.address).join("、") }}</small>
                </div>
                <time>{{ relativeTime(message.receivedAt) }}</time>
              </header>
              <div class="message-body">
                <p v-for="(paragraph, index) in message.body.split(/\n{2,}/)" :key="index">{{ paragraph }}</p>
              </div>
              <footer v-if="message.attachments?.length" class="attachment-row">
                <button
                  v-for="attachment in message.attachments"
                  :key="attachment.id"
                  class="attachment-card"
                  type="button"
                  :disabled="downloadingAttachmentId === attachment.id"
                  :aria-label="`下载 ${attachment.filename}`"
                  @click="downloadAttachment(attachment)"
                >
                  <span class="attachment-card__icon"><FileText :size="19" /></span>
                  <span>
                    <strong>{{ attachment.filename }}</strong>
                    <small>
                      {{ downloadingAttachmentId === attachment.id ? "正在下载…" : `${fileSize(attachment.size)} · ${attachmentType(attachment)}` }}
                    </small>
                  </span>
                </button>
              </footer>
            </article>
          </div>

          <div class="reply-dock">
            <button class="reply-button" type="button" @click="reply">
              <Reply :size="17" /><span>回复 {{ latestMessage?.from.name }}</span><kbd>R</kbd>
            </button>
            <button class="icon-button" type="button" aria-label="全部回复"><Reply :size="17" style="transform: scaleX(-1)" /></button>
            <button class="icon-button" type="button" aria-label="转发"><ArrowRight :size="17" /></button>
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
        <h2>选择一封邮件</h2>
        <p>沉下心读。邮件正文只在本机的加密工作区中展开。</p>
        <div class="shortcut-row">
          <span><kbd>J</kbd><kbd>K</kbd> 浏览</span>
          <span><kbd>E</kbd> 归档</span>
          <span><kbd>S</kbd> 标记</span>
          <span><kbd>C</kbd> 写信</span>
        </div>
      </div>
    </section>

    <ModalShell
      v-if="deleteTarget"
      title="删除邮件"
      eyebrow="DELETE SCOPE"
      size="small"
      @close="closeDeleteDialog"
    >
      <div class="delete-dialog">
        <div class="delete-dialog__intro">
          <span class="delete-dialog__icon"><Trash2 :size="20" /></span>
          <div>
            <strong>{{ deleteTarget.subject || "（无主题）" }}</strong>
            <p>选择这封邮件要从哪里删除。本机删除会把邮件移入当前账户的废纸篓。</p>
          </div>
        </div>

        <div class="delete-choice-grid" role="radiogroup" aria-label="删除范围">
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
              <strong>仅本地删除</strong>
              <small>只从此设备移入废纸篓，服务器上的邮件保持不变。</small>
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
              <strong>服务器端删除</strong>
              <small v-if="deleteTargetSupportsServer">本机移入废纸篓，并提交服务器端删除，同时移入服务器废纸篓。</small>
              <small v-else>当前账户未连接邮件服务器，无法执行服务器端删除。</small>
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
            <strong>记住我的选择，之后不再询问</strong>
            <small>可随时在“设置 → 账户与同步”中更改。</small>
          </span>
        </label>
      </div>

      <template #footer>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" :disabled="deletingThread" @click="closeDeleteDialog">
            取消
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
