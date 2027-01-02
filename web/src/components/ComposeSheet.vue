<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { animate, m, useMotionValue, useTransform } from "motion-v";
import {
  Bold,
  CalendarClock,
  Check,
  FilePenLine,
  Italic,
  Languages,
  Link2,
  List,
  ListOrdered,
  LoaderCircle,
  Maximize2,
  Paperclip,
  Quote,
  RemoveFormatting,
  Send,
  Sparkles,
  Underline,
  Undo2,
  UploadCloud,
  WandSparkles,
  X,
} from "lucide-vue-next";
import UiDateTimePicker from "./UiDateTimePicker.vue";
import UiSelect from "./UiSelect.vue";
import { viewportPixelsToLayout } from "../appearance";
import {
  aiAssistantFeatureEnabled,
  aiAssistantReady,
  aiOutputLanguageOptions,
  aiPolishStyleOptions,
  aiTranslationOptions,
  defaultResultLanguage,
  runAIAssistantAction,
} from "../ai";
import {
  addToast,
  errorMessage,
  loadThreads,
  reloadOutbox,
  state,
} from "../workspace";
import { api } from "../api";
import {
  focusDialog,
  isTopmostDialog,
  lockApplicationBackground,
  trapDialogFocus,
} from "../dialogFocus";
import { fileSize } from "../format";
import { GESTURE_DISMISS_SPRING, GESTURE_SETTLE_SPRING, shouldReduceMotion } from "../motion";
import { shortcutLabel } from "../platform";
import {
  GestureVelocityTracker,
  constrainWithRubberBand,
  resolveTouchGestureAxis,
  shouldCommitGesture,
  type TouchGestureAxis,
} from "../touchGestures";
import {
  runTranslation,
  translationReady as translationServiceReady,
} from "../translation";
import type {
  AIAssistantAction,
  AIOutputLanguage,
  AIPolishStyle,
  AITranslationTarget,
  ComposeInitial,
  Message,
  OutboxItem,
  Participant,
} from "../types";

const { t, locale } = useI18n();
const sendShortcut = shortcutLabel("↵");
interface PendingAttachment {
  id: string;
  filename: string;
  mimeType: string;
  size: number;
  data: string;
}

const maxAttachmentBytes = 20 << 20;
const props = defineProps<{
  initial: ComposeInitial | null;
}>();
const emit = defineEmits<{ close: []; sent: [] }>();
const dialogTitle = computed(() => {
  if (!props.initial) return t("compose.titleNew");
  return props.initial.draftId ? t("mail.editDraft") : t("compose.titleReply");
});
const panel = ref<HTMLElement>();
const editor = ref<HTMLElement>();
let previousFocus = document.activeElement as HTMLElement | null;
let releaseBackground: (() => void) | undefined;
const compactViewport = ref(false);
const compactViewportMaxHeight = 520;
let compactViewportFrame = 0;
const to = ref(props.initial?.to ?? "");
const cc = ref(props.initial?.cc ?? "");
const subject = ref(props.initial?.subject ?? "");
const bodyText = ref(props.initial?.body ?? "");
const availableAccounts = computed(() =>
  state.accounts.filter((account) => account.status !== "disconnected" && account.status !== "needs-setup"),
);
const accountOptions = computed(() =>
  availableAccounts.value.map((item) => ({
    value: item.id,
    label: `${item.name} · ${item.email}`,
  })),
);
const requestedAccount = availableAccounts.value.find((account) => account.id === props.initial?.accountId);
const accountId = ref(requestedAccount?.id ?? availableAccounts.value[0]?.id ?? "");
const showCc = ref(Boolean(cc.value));
const draftId = ref(props.initial?.draftId ?? "");
const sending = ref(false);
const dragging = ref(false);
const draggingFiles = ref(false);
const formError = ref("");
const fileInput = ref<HTMLInputElement>();
const attachments = ref<PendingAttachment[]>(
  (props.initial?.attachments ?? []).map((attachment) => ({
    id: attachment.id,
    filename: attachment.filename,
    mimeType: attachment.mimeType,
    size: attachment.size,
    data: "",
  })),
);
const showSchedule = ref(false);
const scheduleAt = ref("");
const includeSignature = ref(Boolean(state.mailSignature.trim()));
const aiAction = ref<AIAssistantAction | "">("");
const aiUndo = ref<{ bodyText: string; bodyHtml: string } | null>(null);
const aiStatus = ref("");
const aiPolishStyle = ref<AIPolishStyle>("natural");
const aiTargetLanguage = ref<AITranslationTarget>(defaultResultLanguage());
const translationTargetLanguage = ref<AIOutputLanguage>(defaultResultLanguage());
const translationBusy = ref(false);
const initialEditorHtml =
  props.initial?.bodyHtml || plainTextToHtml(props.initial?.body ?? "");
const bodyHtml = ref(initialEditorHtml);
let animation: ReturnType<typeof animate> | undefined;
let dragPointerId: number | null = null;
let dragStartX = 0;
let dragStartY = 0;
let dragBaseOffset = 0;
let dragAxis: TouchGestureAxis = null;
let gestureClosing = false;
let dismissSequence = 0;
let mounted = false;
let fileDragDepth = 0;
const velocityTracker = new GestureVelocityTracker();

const hasDraftContent = computed(() =>
  Boolean(to.value.trim() || subject.value.trim() || bodyText.value.trim() || attachments.value.length),
);
const account = computed(() => state.accounts.find((item) => item.id === accountId.value));
const directionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));
const initialPanelOffset =
  typeof window === "undefined"
    ? 560
    : Math.min(564, window.innerWidth + 24);
const panelOffset = useMotionValue(initialPanelOffset);
const panelX = useTransform(panelOffset, (value) => value * directionMultiplier.value);
const scrimOpacity = useTransform(panelOffset, (value) => {
  const width = Math.max(1, panel.value?.offsetWidth ?? 360);
  return 1 - Math.min(1, Math.max(0, value / width));
});
const signature = computed(() => state.mailSignature.trim());
const scheduleMin = computed(() => localDateTimeValue(new Date(Date.now() + 30_000)));
const scheduleMax = computed(() => localDateTimeValue(new Date(Date.now() + 30 * 24 * 60 * 60 * 1000)));
const aiReady = computed(() => aiAssistantReady());
const aiPolishEnabled = computed(() => aiAssistantFeatureEnabled("polish"));
const aiTranslateEnabled = computed(() => aiAssistantFeatureEnabled("translate"));
const translationReady = computed(() => translationServiceReady());
const translationLanguageOptions = computed(() =>
  aiOutputLanguageOptions.map((option) => ({
    value: option.id,
    label: t(option.key),
  })),
);
const aiTranslationLanguageOptions = computed(() =>
  aiTranslationOptions.map((option) => ({
    value: option.id,
    label: t(option.key),
  })),
);
const aiPolishStyleSelectOptions = computed(() =>
  aiPolishStyleOptions.map((option) => ({
    value: option.id,
    label: t(option.key),
  })),
);

function localDateTimeValue(value: Date): string {
  const local = new Date(value.getTime() - value.getTimezoneOffset() * 60_000);
  return local.toISOString().slice(0, 16);
}

function escapeHTML(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function plainTextToHtml(value: string): string {
  if (!value) return "";
  return `<div>${escapeHTML(value).replaceAll("\n", "<br>")}</div>`;
}

function syncEditor(): void {
  if (!editor.value) return;
  bodyHtml.value = editor.value.innerHTML;
  bodyText.value = (editor.value.innerText ?? "").replace(/\u00a0/g, " ").replace(/\s+$/, "");
}

function onEditorInput(): void {
  aiUndo.value = null;
  aiStatus.value = "";
  syncEditor();
}

function setEditorPlainText(value: string): void {
  const html = plainTextToHtml(value);
  bodyText.value = value;
  bodyHtml.value = html;
  if (editor.value) editor.value.innerHTML = html;
  syncEditor();
}

async function runComposeAI(action: "polish" | "expand" | "translate"): Promise<void> {
  if (aiAction.value) return;
  const content = bodyText.value.trim();
  if (!content) {
    formError.value = t("compose.ai.empty");
    return;
  }
  formError.value = "";
  aiAction.value = action;
  const previous = { bodyText: bodyText.value, bodyHtml: bodyHtml.value };
  try {
    const result = await runAIAssistantAction({
      action,
      content,
      subject: subject.value.trim(),
      style: action === "polish" ? aiPolishStyle.value : undefined,
      targetLanguage: action === "translate" ? aiTargetLanguage.value : undefined,
    });
    aiUndo.value = previous;
    setEditorPlainText(result.content);
    aiStatus.value = t("compose.ai.applied");
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    aiAction.value = "";
  }
}

async function runComposeTranslation(): Promise<void> {
  if (translationBusy.value) return;
  const content = bodyText.value.trim();
  if (!content) {
    formError.value = t("compose.ai.empty");
    return;
  }
  formError.value = "";
  translationBusy.value = true;
  const previous = { bodyText: bodyText.value, bodyHtml: bodyHtml.value };
  try {
    const result = await runTranslation({
      text: content,
      targetLanguage: translationTargetLanguage.value,
    });
    aiUndo.value = previous;
    setEditorPlainText(result.translatedText);
    aiStatus.value = t("compose.translation.applied");
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    translationBusy.value = false;
  }
}

function undoComposeAI(): void {
  const previous = aiUndo.value;
  if (!previous) return;
  bodyText.value = previous.bodyText;
  bodyHtml.value = previous.bodyHtml;
  if (editor.value) editor.value.innerHTML = previous.bodyHtml;
  aiUndo.value = null;
  aiStatus.value = "";
  syncEditor();
}

function formatText(command: string, value?: string): void {
  editor.value?.focus();
  document.execCommand(command, false, value);
  syncEditor();
}

function insertLink(): void {
  const input = window.prompt(t("compose.rich.linkPrompt"), "https://");
  if (!input) return;
  let href = input.trim();
  if (/^[\w.-]+\.[a-z]{2,}/i.test(href)) href = `https://${href}`;
  if (!/^(https?:|mailto:|tel:)/i.test(href)) {
    formError.value = t("compose.rich.invalidLink");
    return;
  }
  formatText("createLink", href);
}

function onEditorPaste(event: ClipboardEvent): void {
  event.preventDefault();
  const text = event.clipboardData?.getData("text/plain") ?? "";
  document.execCommand("insertText", false, text);
  syncEditor();
}

function outgoingBody(): { body: string; bodyHtml: string } {
  let body = bodyText.value.replace(/\s+$/, "");
  let html = bodyHtml.value.trim();
  if (includeSignature.value && signature.value) {
    body += `${body ? "\n\n" : ""}-- \n${signature.value}`;
    const signatureHtml = `<div>-- <br>${escapeHTML(signature.value).replaceAll("\n", "<br>")}</div>`;
    html += `${html ? "<br><br>" : ""}${signatureHtml}`;
  }
  return { body, bodyHtml: html };
}

function attachmentPayload(): Array<{ filename: string; mimeType: string; data: string }> {
  return attachments.value.map((attachment) => ({
    filename: attachment.filename,
    mimeType: attachment.mimeType,
    data: attachment.data,
  }));
}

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
  if (attachments.value.some((attachment) => !attachment.data)) {
    formError.value = t("compose.validation.attachmentRead");
    return false;
  }
  try {
    const saved = await api.post<Message>("/api/v1/drafts", {
      accountId: accountId.value,
      to: parseParticipants(to.value),
      cc: parseParticipants(cc.value),
      subject: subject.value.trim(),
      body: bodyText.value,
      bodyHtml: bodyHtml.value,
      threadId: props.initial?.threadId ?? "",
      draftId: draftId.value,
      attachments: attachmentPayload(),
    });
    draftId.value = saved.id;
    formError.value = "";
    await loadThreads();
    if (!silent) addToast(t("compose.toast.draftSaved"), "success");
    return true;
  } catch (error) {
    formError.value = errorMessage(error);
    return false;
  }
}

async function send(): Promise<void> {
  if (sending.value || !validate()) return;
  let sendAt: string | undefined;
  if (scheduleAt.value) {
    const timestamp = Date.parse(scheduleAt.value);
    const now = Date.now();
    if (!Number.isFinite(timestamp) || timestamp < now + 30_000 || timestamp > now + 30 * 24 * 60 * 60 * 1000) {
      formError.value = t("compose.validation.scheduleRange");
      return;
    }
    sendAt = new Date(timestamp).toISOString();
  }
  if (attachments.value.some((attachment) => !attachment.data)) {
    formError.value = t("compose.validation.attachmentRead");
    return;
  }
  sending.value = true;
  try {
    const content = outgoingBody();
    const item = await api.post<OutboxItem>(
      "/api/v1/outbox",
      {
        accountId: accountId.value,
        to: parseParticipants(to.value),
        cc: parseParticipants(cc.value),
        subject: subject.value.trim(),
        body: content.body,
        bodyHtml: content.bodyHtml,
        threadId: props.initial?.threadId ?? "",
        draftId: draftId.value,
        sendAt,
        attachments: attachmentPayload(),
      },
      { "Idempotency-Key": crypto.randomUUID() },
    );
    addToast(
      item.status === "sent"
        ? t("compose.toast.sent")
        : item.status === "unknown"
          ? t("compose.toast.sentUnknown")
          : sendAt
            ? t("compose.toast.scheduled")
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

async function requestClose(): Promise<boolean> {
  if (sending.value) return false;
  if (hasDraftContent.value && !(await saveDraft(true))) return false;
  emit("close");
  return true;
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
  if (event.button !== 0 || dragPointerId !== null) return;
  dragPointerId = event.pointerId;
  dragStartX = event.clientX;
  dragStartY = event.clientY;
  dragAxis = null;
  dragging.value = false;
  velocityTracker.reset(event.clientX, performance.now());
}

function pointerMove(event: PointerEvent): void {
  if (event.pointerId !== dragPointerId) return;
  velocityTracker.sample(event.clientX, performance.now());
  const deltaX = viewportPixelsToLayout(event.clientX - dragStartX);
  const deltaY = viewportPixelsToLayout(event.clientY - dragStartY);
  if (!dragAxis) {
    dragAxis = resolveTouchGestureAxis(deltaX, deltaY);
    if (!dragAxis) return;
    if (dragAxis !== "horizontal") {
      dragPointerId = null;
      dragAxis = null;
      return;
    }
    animation?.stop();
    animation = undefined;
    dismissSequence += 1;
    gestureClosing = false;
    dragBaseOffset = panelOffset.get();
    dragStartX = event.clientX;
    dragStartY = event.clientY;
    dragging.value = true;
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
    return;
  }
  if (event.cancelable) event.preventDefault();
  const logicalDelta = deltaX * directionMultiplier.value;
  const maximum = (panel.value?.offsetWidth ?? 360) + 24;
  panelOffset.set(constrainWithRubberBand(
    dragBaseOffset + logicalDelta,
    0,
    maximum,
    0.14,
  ));
}

function animatePanelOffset(
  target: number,
  velocity: number,
  spring: typeof GESTURE_SETTLE_SPRING | typeof GESTURE_DISMISS_SPRING = GESTURE_SETTLE_SPRING,
): ReturnType<typeof animate> {
  animation?.stop();
  animation = animate(
    panelOffset,
    target,
    shouldReduceMotion()
      ? { duration: 0.01 }
      : { ...spring, velocity },
  );
  return animation;
}

function dismissPanel(velocity = 0): void {
  const width = panel.value?.offsetWidth ?? 360;
  const current = panelOffset.get();
  const sequence = ++dismissSequence;
  gestureClosing = true;
  const controls = animatePanelOffset(
    width + 24 + Math.max(0, current - width),
    velocity,
    GESTURE_DISMISS_SPRING,
  );
  void controls.finished.then(async () => {
    if (!mounted || sequence !== dismissSequence || !gestureClosing) return;
    const closed = await requestClose();
    if (!closed && mounted && sequence === dismissSequence) {
      gestureClosing = false;
      animatePanelOffset(0, 0);
    }
  }).catch(() => undefined);
}

function finishGesture(velocity: number, cancelled: boolean): void {
  const current = panelOffset.get();
  const width = panel.value?.offsetWidth ?? 360;
  const distance = Math.max(76, width * 0.28);
  const close = !cancelled && shouldCommitGesture({
    offset: current,
    velocity,
    distanceThreshold: distance,
    velocityThreshold: 620,
    cancelVelocityThreshold: 220,
  });
  if (!close) {
    gestureClosing = false;
    animatePanelOffset(0, velocity);
    return;
  }
  dismissPanel(velocity);
}

function pointerUp(event: PointerEvent): void {
  if (event.pointerId !== dragPointerId) return;
  const now = performance.now();
  const velocity =
    event.type === "pointercancel"
      ? 0
      : viewportPixelsToLayout(velocityTracker.velocityAt(now)) * directionMultiplier.value;
  const cancelled = event.type === "pointercancel";
  dragPointerId = null;
  dragging.value = false;
  if ((event.currentTarget as HTMLElement).hasPointerCapture(event.pointerId)) {
    (event.currentTarget as HTMLElement).releasePointerCapture(event.pointerId);
  }
  if (dragAxis === "horizontal") finishGesture(velocity, cancelled);
  dragAxis = null;
}

function onKeydown(event: KeyboardEvent): void {
  if (
    event.defaultPrevented ||
    !isTopmostDialog(panel.value)
  ) {
    return;
  }
  if (event.key === "Escape") {
    if (event.repeat) return;
    event.preventDefault();
    event.stopPropagation();
    dismissPanel();
    return;
  }
  if (
    (event.metaKey || event.ctrlKey) &&
    !event.altKey &&
    event.key === "Enter"
  ) {
    event.preventDefault();
    event.stopPropagation();
    void send();
    return;
  }
  trapDialogFocus(event, panel.value);
}

function updateCompactViewport(): void {
  compactViewportFrame = 0;
  const viewport = window.visualViewport;
  const height = viewport?.height ?? window.innerHeight;
  const scale = viewport?.scale ?? 1;
  compactViewport.value =
    scale <= 1.01 &&
    height > 0 &&
    viewportPixelsToLayout(height) <= compactViewportMaxHeight;
}

function scheduleCompactViewportUpdate(): void {
  if (compactViewportFrame) return;
  compactViewportFrame = window.requestAnimationFrame(updateCompactViewport);
}

onMounted(async () => {
  mounted = true;
  releaseBackground = lockApplicationBackground();
  window.addEventListener("keydown", onKeydown);
  window.addEventListener("resize", scheduleCompactViewportUpdate, { passive: true });
  window.addEventListener("orientationchange", scheduleCompactViewportUpdate, { passive: true });
  window.visualViewport?.addEventListener("resize", scheduleCompactViewportUpdate, { passive: true });
  window.visualViewport?.addEventListener("scroll", scheduleCompactViewportUpdate, { passive: true });
  updateCompactViewport();
  await nextTick();
  focusDialog(panel.value);
  if (editor.value) {
    editor.value.innerHTML = initialEditorHtml;
    syncEditor();
  }
  const reduceMotion = shouldReduceMotion();
  const enterDistance = (panel.value?.offsetWidth ?? 360) + 24;
  panelOffset.set(enterDistance);
  animation = animate(
    panelOffset,
    0,
    reduceMotion
      ? { duration: 0.01 }
      : GESTURE_SETTLE_SPRING,
  );
  for (const attachment of attachments.value) {
    try {
      attachment.data = await api.base64(
        `/api/v1/attachments/${encodeURIComponent(attachment.id)}/download`,
      );
    } catch (error) {
      formError.value = errorMessage(error);
    }
  }
});
onBeforeUnmount(() => {
  mounted = false;
  window.removeEventListener("keydown", onKeydown);
  window.removeEventListener("resize", scheduleCompactViewportUpdate);
  window.removeEventListener("orientationchange", scheduleCompactViewportUpdate);
  window.visualViewport?.removeEventListener("resize", scheduleCompactViewportUpdate);
  window.visualViewport?.removeEventListener("scroll", scheduleCompactViewportUpdate);
  if (compactViewportFrame) window.cancelAnimationFrame(compactViewportFrame);
  animation?.stop();
  releaseBackground?.();
  if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true });
});
</script>

<template>
  <Teleport to="body">
    <div class="compose-layer">
      <m.button
        class="compose-scrim"
        :style="{ opacity: scrimOpacity }"
        type="button"
        :aria-label="t('compose.closeCompose')"
        @click="dismissPanel()"
      ></m.button>
      <m.div class="compose-sheet-frame" :style="{ x: panelX }">
        <section
          ref="panel"
          class="compose-sheet"
          :class="{
            'is-dragging': dragging,
            'is-dropping-files': draggingFiles,
            'is-compact-viewport': compactViewport,
          }"
          role="dialog"
          aria-modal="true"
          :aria-label="dialogTitle"
          tabindex="-1"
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
            <h2>{{ dialogTitle }}</h2>
          </div>
          <button class="icon-button" type="button" :aria-label="t('actions.close')" @pointerdown.stop @click="dismissPanel()">
            <X :size="18" />
          </button>
        </header>

        <form class="compose-form" @submit.prevent="send">
          <label class="compose-from">
            <span class="compose-label">{{ t("compose.from") }}</span>
            <span class="compose-from__control">
              <i :style="{ background: account?.accent }"></i>
              <UiSelect
                v-model="accountId"
                :options="accountOptions"
                :aria-label="t('compose.senderAccount')"
              />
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
          <div class="compose-body compose-body--rich">
            <span class="sr-only">{{ t("compose.body") }}</span>
            <div class="compose-toolbar" role="toolbar" :aria-label="t('compose.rich.toolbar')">
              <button type="button" :aria-label="t('compose.rich.bold')" :title="t('compose.rich.bold')" @mousedown.prevent @click="formatText('bold')"><Bold :size="15" /></button>
              <button type="button" :aria-label="t('compose.rich.italic')" :title="t('compose.rich.italic')" @mousedown.prevent @click="formatText('italic')"><Italic :size="15" /></button>
              <button type="button" :aria-label="t('compose.rich.underline')" :title="t('compose.rich.underline')" @mousedown.prevent @click="formatText('underline')"><Underline :size="15" /></button>
              <span class="compose-toolbar__divider" aria-hidden="true"></span>
              <button type="button" :aria-label="t('compose.rich.list')" :title="t('compose.rich.list')" @mousedown.prevent @click="formatText('insertUnorderedList')"><List :size="16" /></button>
              <button type="button" :aria-label="t('compose.rich.orderedList')" :title="t('compose.rich.orderedList')" @mousedown.prevent @click="formatText('insertOrderedList')"><ListOrdered :size="16" /></button>
              <button type="button" :aria-label="t('compose.rich.quote')" :title="t('compose.rich.quote')" @mousedown.prevent @click="formatText('formatBlock', 'blockquote')"><Quote :size="15" /></button>
              <button type="button" :aria-label="t('compose.rich.link')" :title="t('compose.rich.link')" @mousedown.prevent @click="insertLink"><Link2 :size="15" /></button>
              <button type="button" :aria-label="t('compose.rich.clear')" :title="t('compose.rich.clear')" @mousedown.prevent @click="formatText('removeFormat')"><RemoveFormatting :size="15" /></button>
            </div>
            <div v-if="aiReady" class="compose-ai-bar">
              <span class="compose-ai-bar__label"><Sparkles :size="14" /> {{ t("compose.ai.title") }}</span>
              <div class="compose-ai-bar__actions" role="group" :aria-label="t('compose.ai.title')">
                <span v-if="aiPolishEnabled" class="compose-ai-action-group">
                  <button type="button" :disabled="Boolean(aiAction) || !bodyText.trim()" @mousedown.prevent @click="runComposeAI('polish')">
                    <LoaderCircle v-if="aiAction === 'polish'" class="spinning" :size="14" />
                    <WandSparkles v-else :size="14" />
                    {{ aiAction === "polish" ? t("compose.ai.polishing") : t("compose.ai.polish") }}
                  </button>
                  <UiSelect
                    v-model="aiPolishStyle"
                    class="compose-ai-select"
                    :disabled="Boolean(aiAction)"
                    :options="aiPolishStyleSelectOptions"
                    :aria-label="t('compose.ai.styleLabel')"
                  />
                </span>
                <button type="button" :disabled="Boolean(aiAction) || !bodyText.trim()" @mousedown.prevent @click="runComposeAI('expand')">
                  <LoaderCircle v-if="aiAction === 'expand'" class="spinning" :size="14" />
                  <Maximize2 v-else :size="14" />
                  {{ aiAction === "expand" ? t("compose.ai.expanding") : t("compose.ai.expand") }}
                </button>
              </div>
            </div>
            <p v-if="aiReady || translationReady" class="compose-ai-note" :class="{ 'is-result': aiStatus }" role="status">
              {{
                aiStatus ||
                (aiReady
                  ? t("compose.ai.privacy")
                  : t("compose.translation.privacy"))
              }}
            </p>
            <div
              ref="editor"
              class="compose-editor"
              contenteditable="true"
              role="textbox"
              aria-multiline="true"
              :aria-label="t('compose.body')"
              :data-placeholder="t('compose.placeholders.body')"
              @input="onEditorInput"
              @paste="onEditorPaste"
            ></div>
            <div v-if="signature" class="compose-signature">
              <div>
                <span>{{ t("compose.signature") }}</span>
                <p>{{ signature }}</p>
              </div>
              <label>
                <input
                  v-model="includeSignature"
                  class="ui-checkbox-input"
                  type="checkbox"
                  :aria-label="t('compose.includeSignature')"
                />
                <span class="ui-checkbox-mark"><Check v-if="includeSignature" :size="13" /></span>
                <span class="compose-signature__label">{{ t("compose.includeSignature") }}</span>
              </label>
            </div>
          </div>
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
          <div v-if="showSchedule" class="compose-schedule">
            <label>
              <CalendarClock :size="16" />
              <span>{{ t("compose.scheduleLabel") }}</span>
              <UiDateTimePicker
                v-model="scheduleAt"
                mode="datetime-local"
                :min="scheduleMin"
                :max="scheduleMax"
                :aria-label="t('compose.scheduleLabel')"
              />
            </label>
            <button v-if="scheduleAt" type="button" :aria-label="t('compose.scheduleClear')" :title="t('compose.scheduleClear')" @click="scheduleAt = ''">
              <X :size="14" />
            </button>
            <small>{{ t("compose.scheduleHint") }}</small>
          </div>
          <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
          <footer
            class="compose-footer"
            :class="{
              'has-ai': aiReady,
              'has-translation-tools': translationReady || aiTranslateEnabled,
            }"
          >
            <div
              v-if="translationReady || aiTranslateEnabled"
              class="compose-footer__translation-tools"
            >
              <div
                v-if="translationReady"
                class="compose-translation-tool compose-translation-tool--standard"
              >
                <UiSelect
                  v-model="translationTargetLanguage"
                  class="compose-ai-select compose-translation-select"
                  :options="translationLanguageOptions"
                  :disabled="translationBusy"
                  :aria-label="t('compose.translation.languageLabel')"
                />
                <button
                  class="compose-translation-action"
                  type="button"
                  :disabled="translationBusy || Boolean(aiAction) || !bodyText.trim()"
                  @mousedown.prevent
                  @click="runComposeTranslation"
                >
                  <LoaderCircle v-if="translationBusy" class="spinning" :size="14" />
                  <Languages v-else :size="14" />
                  <span>
                    {{
                      translationBusy
                        ? t("compose.translation.translating")
                        : t("compose.translation.translate")
                    }}
                  </span>
                </button>
              </div>
              <span
                v-if="translationReady && aiTranslateEnabled"
                class="compose-translation-tools__divider"
                aria-hidden="true"
              ></span>
              <div
                v-if="aiTranslateEnabled"
                class="compose-translation-tool compose-translation-tool--ai"
              >
                <UiSelect
                  v-model="aiTargetLanguage"
                  class="compose-ai-select compose-translation-select"
                  :options="aiTranslationLanguageOptions"
                  :disabled="Boolean(aiAction)"
                  :aria-label="t('compose.ai.languageLabel')"
                />
                <button
                  class="compose-translation-action"
                  type="button"
                  :disabled="Boolean(aiAction) || translationBusy || !bodyText.trim()"
                  @mousedown.prevent
                  @click="runComposeAI('translate')"
                >
                  <LoaderCircle v-if="aiAction === 'translate'" class="spinning" :size="14" />
                  <Sparkles v-else :size="14" />
                  <span>
                    {{
                      aiAction === "translate"
                        ? t("compose.ai.translating")
                        : t("compose.ai.translate")
                    }}
                  </span>
                </button>
              </div>
              <button
                v-if="aiUndo"
                class="compose-translation-undo"
                type="button"
                :disabled="Boolean(aiAction) || translationBusy"
                :aria-label="t('compose.ai.undo')"
                :title="t('compose.ai.undo')"
                @click="undoComposeAI"
              >
                <Undo2 :size="14" />
              </button>
            </div>
            <div class="compose-footer__left">
              <button
                class="button button--ghost button--compact"
                type="button"
                :disabled="sending"
                :aria-label="t('compose.addAttachment')"
                :title="t('compose.addAttachment')"
                @click="chooseFiles"
              >
                <Paperclip :size="16" />
                <span class="compose-footer__label">{{ t("compose.addAttachment") }}</span>
              </button>
              <button
                class="button button--ghost button--compact"
                type="button"
                :disabled="sending"
                :aria-label="t('compose.saveDraft')"
                :title="t('compose.saveDraft')"
                @click="saveDraft()"
              >
                <FilePenLine :size="16" />
                <span class="compose-footer__label">{{ t("compose.saveDraft") }}</span>
              </button>
              <button
                class="button button--ghost button--compact compose-schedule-toggle"
                :class="{ 'is-active': scheduleAt }"
                type="button"
                :disabled="sending"
                :aria-label="t('compose.schedule')"
                :title="t('compose.schedule')"
                @click="showSchedule = !showSchedule"
              >
                <CalendarClock :size="16" />
                <span class="compose-footer__label">{{ t("compose.schedule") }}</span>
              </button>
              <span class="compose-hint"><Sparkles :size="13" /> {{ t("compose.privacyHint") }}</span>
            </div>
            <button class="button button--primary" type="submit" :disabled="sending || !availableAccounts.length">
              <span>{{ sending ? t(scheduleAt ? "compose.scheduling" : "compose.sending") : t(scheduleAt ? "compose.scheduleSend" : "compose.send") }}</span>
              <Send :size="16" />
              <kbd>{{ sendShortcut }}</kbd>
            </button>
          </footer>
        </form>
        </section>
      </m.div>
    </div>
  </Teleport>
</template>
