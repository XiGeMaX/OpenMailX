<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { animate } from "motion";
import { ChevronDown, FilePenLine, Paperclip, Send, Sparkles, UploadCloud, X } from "lucide-vue-next";
import {
  addToast,
  errorMessage,
  loadThreads,
  reloadOutbox,
  state,
} from "../workspace";
import { api } from "../api";
import { fileSize } from "../format";
import type { Message, OutboxItem, Participant } from "../types";

const { t, locale } = useI18n();
interface PendingAttachment {
  id: string;
  filename: string;
  mimeType: string;
  size: number;
  data: string;
}

const maxAttachmentBytes = 20 << 20;
const props = defineProps<{
  initial: { to: string; subject: string; threadId?: string; body?: string } | null;
}>();
const emit = defineEmits<{ close: []; sent: [] }>();
const panel = ref<HTMLElement>();
const to = ref(props.initial?.to ?? "");
const cc = ref("");
const subject = ref(props.initial?.subject ?? "");
const body = ref(props.initial?.body ?? "");
const availableAccounts = computed(() =>
  state.accounts.filter((account) => account.status !== "disconnected" && account.status !== "needs-setup"),
);
const accountId = ref(availableAccounts.value[0]?.id ?? "");
const showCc = ref(Boolean(cc.value));
const sending = ref(false);
const dragging = ref(false);
const draggingFiles = ref(false);
const formError = ref("");
const fileInput = ref<HTMLInputElement>();
const attachments = ref<PendingAttachment[]>([]);
let animation: ReturnType<typeof animate> | undefined;
let dragStartX = 0;
let lastX = 0;
let lastTime = 0;
let dragVelocity = 0;
let currentX = 0;
let fileDragDepth = 0;

const hasDraftContent = computed(() => Boolean(to.value.trim() || subject.value.trim() || body.value.trim()));
const account = computed(() => state.accounts.find((item) => item.id === accountId.value));
const directionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));

function parseParticipants(raw: string): Participant[] {
  return raw
    .split(/[,;\n]+/)
    .map((value) => value.trim())
    .filter(Boolean)
    .map((address) => {
      const match = address.match(/^(.*?)\s*<([^>]+)>$/);
      if (match) return { name: match[1].replace(/^["']|["']$/g, "").trim(), address: match[2].trim() };
      return { name: address.split("@")[0].replace(/[._-]/g, " "), address };
    });
}

function validEmail(address: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(address);
}

function validate(): boolean {
  formError.value = "";
  const recipients = parseParticipants(to.value);
  if (!accountId.value) {
    formError.value = t("compose.validation.accountRequired");
    return false;
  }
  if (account.value?.status === "disconnected" || account.value?.status === "needs-setup") {
    formError.value = t("compose.validation.accountUnavailable");
    return false;
  }
  if (!recipients.length || recipients.some((recipient) => !validEmail(recipient.address))) {
    formError.value = t("compose.validation.invalidRecipient");
    return false;
  }
  if (!subject.value.trim()) {
    formError.value = t("compose.validation.subjectRequired");
    return false;
  }
  return true;
}

async function saveDraft(silent = false): Promise<boolean> {
  if (!hasDraftContent.value || !accountId.value) {
    if (!silent) formError.value = t("compose.validation.emptyDraft");
    return false;
  }
  if (!silent && attachments.value.length) {
    formError.value = t("compose.validation.draftAttachments");
    return false;
  }
  try {
    await api.post<Message>("/api/v1/drafts", {
      accountId: accountId.value,
      to: parseParticipants(to.value),
      cc: parseParticipants(cc.value),
      subject: subject.value.trim(),
      body: body.value,
      threadId: props.initial?.threadId ?? "",
    });
    await loadThreads();
    if (!silent) addToast(t("compose.toast.draftSaved"), "success");
    return true;
  } catch (error) {
    if (!silent) formError.value = errorMessage(error);
    return false;
  }
}

async function send(): Promise<void> {
  if (sending.value || !validate()) return;
  sending.value = true;
  try {
    const item = await api.post<OutboxItem>(
      "/api/v1/outbox",
      {
        accountId: accountId.value,
        to: parseParticipants(to.value),
        cc: parseParticipants(cc.value),
        subject: subject.value.trim(),
        body: body.value,
        threadId: props.initial?.threadId ?? "",
        attachments: attachments.value.map((attachment) => ({
          filename: attachment.filename,
          mimeType: attachment.mimeType,
          data: attachment.data,
        })),
      },
      { "Idempotency-Key": crypto.randomUUID() },
    );
    addToast(
      item.status === "sent"
        ? t("compose.toast.sent")
        : item.status === "unknown"
          ? t("compose.toast.sentUnknown")
          : t("compose.toast.queued"),
      item.status === "unknown" ? "danger" : "success",
    );
    await loadThreads();
    await reloadOutbox();
    emit("sent");
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    sending.value = false;
  }
}

async function requestClose(): Promise<void> {
  if (sending.value) return;
  if (attachments.value.length) {
    const discard = window.confirm(t("compose.confirmDiscard"));
    if (!discard) return;
  }
  if (hasDraftContent.value) await saveDraft(true);
  emit("close");
}

function attachmentTotal(): number {
  return attachments.value.reduce((total, attachment) => total + attachment.size, 0);
}

function readAsBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error("attachment-read-failed"));
    reader.onload = () => {
      const value = String(reader.result ?? "");
      const comma = value.indexOf(",");
      if (comma < 0 || comma === value.length - 1) reject(new Error("attachment-encode-failed"));
      else resolve(value.slice(comma + 1));
    };
    reader.readAsDataURL(file);
  });
}

async function addFiles(files: FileList | File[]): Promise<void> {
  const incoming = Array.from(files);
  if (!incoming.length) return;
  formError.value = "";
  const total = attachmentTotal() + incoming.reduce((sum, file) => sum + file.size, 0);
  if (total > maxAttachmentBytes) {
    formError.value = t("compose.validation.attachmentSize");
    return;
  }
  if (incoming.some((file) => file.size === 0)) {
    formError.value = t("compose.validation.emptyFile");
    return;
  }
  try {
    for (const file of incoming) {
      const data = await readAsBase64(file);
      attachments.value.push({
        id: crypto.randomUUID(),
        filename: file.name,
        mimeType: file.type || "application/octet-stream",
        size: file.size,
        data,
      });
    }
  } catch {
    formError.value = t("compose.validation.attachmentRead");
  }
}

function chooseFiles(): void {
  fileInput.value?.click();
}

async function onFileChange(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  if (input.files) await addFiles(input.files);
  input.value = "";
}

function removeAttachment(id: string): void {
  attachments.value = attachments.value.filter((attachment) => attachment.id !== id);
}

function onFileDragEnter(event: DragEvent): void {
  if (!event.dataTransfer?.types.includes("Files")) return;
  fileDragDepth++;
  draggingFiles.value = true;
}

function onFileDragLeave(event: DragEvent): void {
  if (!draggingFiles.value) return;
  fileDragDepth = Math.max(0, fileDragDepth - 1);
  if (fileDragDepth === 0) draggingFiles.value = false;
}

async function onFileDrop(event: DragEvent): Promise<void> {
  fileDragDepth = 0;
  draggingFiles.value = false;
  if (event.dataTransfer?.files.length) await addFiles(event.dataTransfer.files);
}

function pointerDown(event: PointerEvent): void {
  if (event.button !== 0) return;
  animation?.stop();
  dragging.value = true;
  dragStartX = event.clientX;
  lastX = event.clientX;
  lastTime = performance.now();
  dragVelocity = 0;
  panel.value?.setPointerCapture(event.pointerId);
}

function pointerMove(event: PointerEvent): void {
  if (!dragging.value) return;
  const now = performance.now();
  const delta = Math.max(0, (event.clientX - dragStartX) * directionMultiplier.value);
  if (now > lastTime) {
    dragVelocity =
      dragVelocity * 0.55 + (((event.clientX - lastX) / (now - lastTime)) * 1000 * directionMultiplier.value) * 0.45;
  }
  lastX = event.clientX;
  lastTime = now;
  currentX = delta;
  if (panel.value) panel.value.style.transform = `translate3d(${delta * directionMultiplier.value}px, 0, 0)`;
}

function pointerUp(event: PointerEvent): void {
  if (!dragging.value) return;
  dragging.value = false;
  panel.value?.releasePointerCapture?.(event.pointerId);
  if (currentX > 96 || dragVelocity > 650) {
    void requestClose();
    return;
  }
  if (panel.value) {
    animation = animate(
      panel.value,
      { transform: "translate3d(0px, 0, 0)" },
      { type: "spring", bounce: 0.12, duration: 0.34, velocity: -dragVelocity * directionMultiplier.value },
    );
  }
  currentX = 0;
  dragVelocity = 0;
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") void requestClose();
  if ((event.metaKey || event.ctrlKey) && event.key === "Enter") void send();
}

onMounted(async () => {
  window.addEventListener("keydown", onKeydown);
  await nextTick();
  const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (panel.value) {
    animation = animate(
      panel.value,
      reduceMotion
        ? { opacity: [0, 1] }
        : {
            opacity: [0, 1],
            transform: [
              `translate3d(${560 * directionMultiplier.value}px, 0, 0)`,
              "translate3d(0px, 0, 0)",
            ],
          },
      { type: "spring", bounce: 0.06, duration: 0.42 },
    );
  }
});
onBeforeUnmount(() => {
  window.removeEventListener("keydown", onKeydown);
  animation?.stop();
});
</script>

<template>
  <Teleport to="body">
    <div class="compose-layer">
      <button class="compose-scrim" type="button" :aria-label="t('compose.closeCompose')" @click="requestClose"></button>
      <section
        ref="panel"
        class="compose-sheet"
        :class="{ 'is-dragging': dragging, 'is-dropping-files': draggingFiles }"
        role="dialog"
        aria-modal="true"
        :aria-label="t('compose.titleNew')"
        @dragenter.prevent="onFileDragEnter"
        @dragover.prevent
        @dragleave.prevent="onFileDragLeave"
        @drop.prevent="onFileDrop"
      >
        <Transition name="drop-zone">
          <div v-if="draggingFiles" class="compose-drop-zone" aria-hidden="true">
            <span><UploadCloud :size="27" /></span>
            <strong>{{ t("compose.dropTitle") }}</strong>
            <small>{{ t("compose.dropNote") }}</small>
          </div>
        </Transition>
        <header class="compose-header" @pointerdown="pointerDown" @pointermove="pointerMove" @pointerup="pointerUp" @pointercancel="pointerUp">
          <div>
            <p class="eyebrow">{{ t("compose.eyebrow") }}</p>
            <h2>{{ props.initial ? t("compose.titleReply") : t("compose.titleNew") }}</h2>
          </div>
          <button class="icon-button" type="button" :aria-label="t('actions.close')" @pointerdown.stop @click="requestClose">
            <X :size="18" />
          </button>
        </header>

        <form class="compose-form" @submit.prevent="send">
          <label class="compose-from">
            <span class="compose-label">{{ t("compose.from") }}</span>
            <span class="compose-from__control">
              <i :style="{ background: account?.accent }"></i>
              <select v-model="accountId" :aria-label="t('compose.senderAccount')">
                <option v-for="item in availableAccounts" :key="item.id" :value="item.id">{{ item.name }} · {{ item.email }}</option>
              </select>
              <ChevronDown :size="14" />
            </span>
          </label>
          <label class="compose-line">
            <span class="compose-label">{{ t("compose.to") }}</span>
            <input v-model="to" autofocus autocomplete="off" :placeholder="t('compose.placeholders.to')" />
            <button v-if="!showCc" class="compose-inline-action" type="button" @click="showCc = true">{{ t("compose.showCc") }}</button>
          </label>
          <label v-if="showCc" class="compose-line">
            <span class="compose-label">{{ t("compose.cc") }}</span>
            <input v-model="cc" autocomplete="off" placeholder="separate@example.com" />
          </label>
          <label class="compose-line">
            <span class="compose-label">{{ t("compose.subject") }}</span>
            <input v-model="subject" autocomplete="off" :placeholder="t('compose.placeholders.subject')" />
          </label>
          <label class="compose-body">
            <span class="sr-only">{{ t("compose.body") }}</span>
            <textarea v-model="body" rows="14" :placeholder="t('compose.placeholders.body')"></textarea>
          </label>
          <input ref="fileInput" class="sr-only" type="file" multiple @change="onFileChange" />
          <TransitionGroup
            v-if="attachments.length"
            name="attachment-chip"
            tag="div"
            class="compose-attachments"
            :aria-label="t('compose.attachments')"
          >
            <div v-for="attachment in attachments" :key="attachment.id" class="compose-attachment">
              <span><Paperclip :size="15" /></span>
              <span>
                <strong>{{ attachment.filename }}</strong>
                <small>{{ fileSize(attachment.size) }}</small>
              </span>
              <button type="button" :aria-label="t('compose.removeAttachment', { name: attachment.filename })" @click="removeAttachment(attachment.id)">
                <X :size="14" />
              </button>
            </div>
          </TransitionGroup>
          <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
          <footer class="compose-footer">
            <div class="compose-footer__left">
              <button class="button button--ghost button--compact" type="button" :disabled="sending" @click="chooseFiles">
                <Paperclip :size="16" /> {{ t("compose.addAttachment") }}
              </button>
              <button class="button button--ghost button--compact" type="button" :disabled="sending" @click="saveDraft()">
                <FilePenLine :size="16" /> {{ t("compose.saveDraft") }}
              </button>
              <span class="compose-hint"><Sparkles :size="13" /> {{ t("compose.privacyHint") }}</span>
            </div>
            <button class="button button--primary" type="submit" :disabled="sending || !availableAccounts.length">
              <span>{{ sending ? t("compose.sending") : t("compose.send") }}</span>
              <Send :size="16" />
              <kbd>⌘ ↵</kbd>
            </button>
          </footer>
        </form>
      </section>
    </div>
  </Teleport>
</template>
