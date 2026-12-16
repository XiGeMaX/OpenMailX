<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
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
    formError.value = "请选择一个发件账户。";
    return false;
  }
  if (account.value?.status === "disconnected" || account.value?.status === "needs-setup") {
    formError.value = "这个账户当前无法发信，请先在设置中重新连接。";
    return false;
  }
  if (!recipients.length || recipients.some((recipient) => !validEmail(recipient.address))) {
    formError.value = "请填写有效的收件人邮箱地址。";
    return false;
  }
  if (!subject.value.trim()) {
    formError.value = "请填写邮件主题。";
    return false;
  }
  return true;
}

async function saveDraft(silent = false): Promise<boolean> {
  if (!hasDraftContent.value || !accountId.value) {
    if (!silent) formError.value = "需要至少填写收件人、主题或正文才能保存草稿。";
    return false;
  }
  if (!silent && attachments.value.length) {
    formError.value = "当前版本草稿暂不支持附件。请移除附件后再保存，或直接发送邮件。";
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
    if (!silent) addToast("草稿已保存。", "success");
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
        ? "邮件已发送。"
        : item.status === "unknown"
          ? "发送状态暂时无法确认，请检查发送队列与服务器已发送文件夹。"
          : "邮件已加入发送队列。",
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
    const discard = window.confirm("当前版本的草稿不会保存附件。关闭将丢弃已添加的附件，是否继续？");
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
    reader.onerror = () => reject(new Error("无法读取所选附件。"));
    reader.onload = () => {
      const value = String(reader.result ?? "");
      const comma = value.indexOf(",");
      if (comma < 0 || comma === value.length - 1) reject(new Error("无法编码所选附件。"));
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
    formError.value = "附件合计不能超过 20 MB。";
    return;
  }
  if (incoming.some((file) => file.size === 0)) {
    formError.value = "不能添加空文件。";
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
  } catch (error) {
    formError.value = errorMessage(error);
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
  const delta = Math.max(0, event.clientX - dragStartX);
  if (now > lastTime) dragVelocity = dragVelocity * 0.55 + (((event.clientX - lastX) / (now - lastTime)) * 1000) * 0.45;
  lastX = event.clientX;
  lastTime = now;
  currentX = delta;
  if (panel.value) panel.value.style.transform = `translate3d(${delta}px, 0, 0)`;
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
      { type: "spring", bounce: 0.12, duration: 0.34, velocity: -dragVelocity },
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
        : { opacity: [0, 1], transform: ["translate3d(560px, 0, 0)", "translate3d(0px, 0, 0)"] },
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
      <button class="compose-scrim" type="button" aria-label="关闭写信" @click="requestClose"></button>
      <section
        ref="panel"
        class="compose-sheet"
        :class="{ 'is-dragging': dragging, 'is-dropping-files': draggingFiles }"
        role="dialog"
        aria-modal="true"
        aria-label="新邮件"
        @dragenter.prevent="onFileDragEnter"
        @dragover.prevent
        @dragleave.prevent="onFileDragLeave"
        @drop.prevent="onFileDrop"
      >
        <Transition name="drop-zone">
          <div v-if="draggingFiles" class="compose-drop-zone" aria-hidden="true">
            <span><UploadCloud :size="27" /></span>
            <strong>松开以添加附件</strong>
            <small>最多 20 MB，附件只随这封邮件发送</small>
          </div>
        </Transition>
        <header class="compose-header" @pointerdown="pointerDown" @pointermove="pointerMove" @pointerup="pointerUp" @pointercancel="pointerUp">
          <div>
            <p class="eyebrow">QUIET BY DESIGN</p>
            <h2>{{ props.initial ? "回复邮件" : "新邮件" }}</h2>
          </div>
          <button class="icon-button" type="button" aria-label="关闭" @pointerdown.stop @click="requestClose">
            <X :size="18" />
          </button>
        </header>

        <form class="compose-form" @submit.prevent="send">
          <label class="compose-from">
            <span class="compose-label">发件人</span>
            <span class="compose-from__control">
              <i :style="{ background: account?.accent }"></i>
              <select v-model="accountId" aria-label="发件账户">
                <option v-for="item in availableAccounts" :key="item.id" :value="item.id">{{ item.name }} · {{ item.email }}</option>
              </select>
              <ChevronDown :size="14" />
            </span>
          </label>
          <label class="compose-line">
            <span class="compose-label">收件人</span>
            <input v-model="to" autofocus autocomplete="off" placeholder="姓名或邮箱，多个地址用逗号分隔" />
            <button v-if="!showCc" class="compose-inline-action" type="button" @click="showCc = true">密送 / 抄送</button>
          </label>
          <label v-if="showCc" class="compose-line">
            <span class="compose-label">抄送</span>
            <input v-model="cc" autocomplete="off" placeholder="separate@example.com" />
          </label>
          <label class="compose-line">
            <span class="compose-label">主题</span>
            <input v-model="subject" autocomplete="off" placeholder="这封邮件关于什么？" />
          </label>
          <label class="compose-body">
            <span class="sr-only">正文</span>
            <textarea v-model="body" rows="14" placeholder="写点什么…"></textarea>
          </label>
          <input ref="fileInput" class="sr-only" type="file" multiple @change="onFileChange" />
          <TransitionGroup
            v-if="attachments.length"
            name="attachment-chip"
            tag="div"
            class="compose-attachments"
            aria-label="待发送附件"
          >
            <div v-for="attachment in attachments" :key="attachment.id" class="compose-attachment">
              <span><Paperclip :size="15" /></span>
              <span>
                <strong>{{ attachment.filename }}</strong>
                <small>{{ fileSize(attachment.size) }}</small>
              </span>
              <button type="button" :aria-label="`移除 ${attachment.filename}`" @click="removeAttachment(attachment.id)">
                <X :size="14" />
              </button>
            </div>
          </TransitionGroup>
          <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
          <footer class="compose-footer">
            <div class="compose-footer__left">
              <button class="button button--ghost button--compact" type="button" :disabled="sending" @click="chooseFiles">
                <Paperclip :size="16" /> 添加附件
              </button>
              <button class="button button--ghost button--compact" type="button" :disabled="sending" @click="saveDraft()">
                <FilePenLine :size="16" /> 存为草稿
              </button>
              <span class="compose-hint"><Sparkles :size="13" /> 正文与附件不上传云端</span>
            </div>
            <button class="button button--primary" type="submit" :disabled="sending || !availableAccounts.length">
              <span>{{ sending ? "正在发送…" : "发送" }}</span>
              <Send :size="16" />
              <kbd>⌘ ↵</kbd>
            </button>
          </footer>
        </form>
      </section>
    </div>
  </Teleport>
</template>
