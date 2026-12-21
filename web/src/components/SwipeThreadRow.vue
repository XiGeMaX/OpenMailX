<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { useI18n } from "vue-i18n";
import { animate } from "motion-v";
import { Archive, Flag, Inbox, RotateCcw, Star, Trash2 } from "lucide-vue-next";
import type { Thread } from "../types";
import { viewportPixelsToLayout } from "../appearance";
import { avatarTone, initials, relativeTime } from "../format";
import { shouldReduceMotion } from "../motion";
import MotionTabSlider from "./MotionTabSlider.vue";

const { t, locale } = useI18n();
const props = defineProps<{
  thread: Thread;
  selected: boolean;
  accountColor: string;
  folderRole?: string;
}>();
const emit = defineEmits<{
  select: [];
  archive: [];
  flag: [];
  restore: [];
  deleteForever: [];
  notSpam: [];
  trash: [];
}>();
const row = ref<HTMLElement>();
const offset = ref(0);
const dragging = ref(false);
const directionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));
let pointerId: number | null = null;
let startX = 0;
let lastX = 0;
let lastTime = 0;
let velocity = 0;
let moved = false;
let animation: ReturnType<typeof animate> | undefined;
let suppressClick = false;

const sender = computed(() => props.thread.participants.find((item) => item.address !== "hello@aster.studio") ?? props.thread.participants[0]);
const senderName = computed(() => sender.value?.name || sender.value?.address || t("mail.unknownSender"));
const preview = computed(() => truncate(props.thread.preview, 92));
const startAction = computed(() => {
  if (props.folderRole === "trash") {
    return { label: t("mail.actions.restore"), icon: RotateCcw, className: "thread-swipe-action--restore" };
  }
  if (props.folderRole === "junk") {
    return { label: t("mail.actions.notSpam"), icon: Inbox, className: "thread-swipe-action--not-spam" };
  }
  return { label: t("actions.flag"), icon: Flag, className: "thread-swipe-action--flag" };
});
const endAction = computed(() => {
  if (props.folderRole === "trash") {
    return { label: t("mail.actions.deleteForever"), icon: Trash2, className: "thread-swipe-action--delete" };
  }
  if (props.folderRole === "junk") {
    return { label: t("actions.delete"), icon: Trash2, className: "thread-swipe-action--trash" };
  }
  return { label: t("actions.archive"), icon: Archive, className: "thread-swipe-action--archive" };
});

function truncate(value: string, amount: number): string {
  return value.length > amount ? `${value.slice(0, amount)}…` : value;
}

function rubberband(value: number, limit: number): number {
  const absolute = Math.abs(value);
  if (absolute <= limit) return value;
  const overshoot = absolute - limit;
  const resisted = limit + (overshoot * 34) / (34 + overshoot);
  return Math.sign(value) * resisted;
}

function pointerDown(event: PointerEvent): void {
  if (event.button !== 0) return;
  animation?.stop();
  pointerId = event.pointerId;
  startX = event.clientX;
  lastX = event.clientX;
  lastTime = performance.now();
  velocity = 0;
  moved = false;
  suppressClick = false;
  dragging.value = true;
  row.value?.setPointerCapture(event.pointerId);
}

function pointerMove(event: PointerEvent): void {
  if (!dragging.value || event.pointerId !== pointerId) return;
  const now = performance.now();
  const delta = viewportPixelsToLayout(event.clientX - startX) * directionMultiplier.value;
  if (Math.abs(delta) > 8) moved = true;
  if (now > lastTime) {
    const instantaneous =
      (viewportPixelsToLayout(event.clientX - lastX) / (now - lastTime)) *
      1000 *
      directionMultiplier.value;
    velocity = velocity * 0.55 + instantaneous * 0.45;
  }
  lastX = event.clientX;
  lastTime = now;
  offset.value = rubberband(delta, 112);
}

function restoreVelocity(): void {
  if (!row.value) return;
  const reduceMotion = shouldReduceMotion();
  animation = animate(
    row.value,
    { transform: "translate3d(0px, 0, 0)" },
    reduceMotion
      ? { duration: 0.01 }
      : { type: "spring", bounce: 0.16, duration: 0.36, velocity: -velocity * directionMultiplier.value },
  );
  offset.value = 0;
}

function emitSwipeAction(side: "start" | "end"): void {
  if (props.folderRole === "trash") {
    if (side === "start") emit("restore");
    else emit("deleteForever");
    return;
  }
  if (props.folderRole === "junk") {
    if (side === "start") emit("notSpam");
    else emit("trash");
    return;
  }
  if (side === "start") emit("flag");
  else emit("archive");
}

function pointerUp(event: PointerEvent): void {
  if (!dragging.value || event.pointerId !== pointerId) return;
  dragging.value = false;
  row.value?.releasePointerCapture?.(event.pointerId);
  const current = offset.value;
  const shouldArchive = current < -72 || velocity < -620;
  const shouldFlag = current > 72 || velocity > 620;
  if (shouldArchive) {
    suppressClick = true;
    offset.value = 0;
    emitSwipeAction("end");
  } else if (shouldFlag) {
    suppressClick = true;
    offset.value = 0;
    emitSwipeAction("start");
  } else {
    restoreVelocity();
  }
  pointerId = null;
}

function click(): void {
  if (moved || suppressClick) {
    suppressClick = false;
    return;
  }
  emit("select");
}

onBeforeUnmount(() => animation?.stop());
</script>

<template>
  <article class="thread-row-wrap" :class="{ 'is-selected': props.selected }">
    <div class="thread-swipe-action" :class="[startAction.className, { 'is-visible': offset > 12 }]" aria-hidden="true">
      <component :is="startAction.icon" :size="19" />
      <span>{{ startAction.label }}</span>
    </div>
    <div class="thread-swipe-action" :class="[endAction.className, { 'is-visible': offset < -12 }]" aria-hidden="true">
      <component :is="endAction.icon" :size="19" />
      <span>{{ endAction.label }}</span>
    </div>
    <button
      ref="row"
      class="thread-row"
      :class="{ 'is-unread': !props.thread.isRead, 'is-dragging': dragging }"
      type="button"
      :style="{
        '--account-color': props.accountColor,
        '--choice-soft': props.accountColor,
        transform: `translate3d(${offset * directionMultiplier}px, 0, 0)`,
      }"
      @pointerdown="pointerDown"
      @pointermove="pointerMove"
      @pointerup="pointerUp"
      @pointercancel="pointerUp"
      @click="click"
    >
      <MotionTabSlider
        :active="props.selected"
        layout-id="mail-thread-selection-slider"
        border-radius="var(--radius)"
        variant="account"
      />
      <span class="thread-avatar" :class="`avatar-tone--${avatarTone(senderName)}`">{{ initials(senderName) }}</span>
      <span class="thread-row__main">
        <span class="thread-row__topline">
          <strong>{{ senderName }}</strong>
        </span>
        <span class="thread-row__subject">{{ props.thread.subject }}</span>
        <span class="thread-row__preview">{{ preview }}</span>
      </span>
      <span class="thread-row__aside">
        <span class="thread-row__meta">
          <span
            v-if="!props.thread.isRead"
            class="thread-row__unread-dot"
            aria-hidden="true"
            :title="t('mail.unreadIndicator')"
          ></span>
          <span v-if="!props.thread.isRead" class="sr-only">{{ t("mail.unreadIndicator") }}</span>
          <time>{{ relativeTime(props.thread.contentAt) }}</time>
        </span>
        <span class="thread-row__markers">
          <Star v-if="props.thread.isFlagged" :size="13" fill="currentColor" />
          <span v-if="props.thread.hasAttachments" class="paperclip" :aria-label="t('mail.hasAttachments')"></span>
          <span v-if="props.thread.messageCount > 1" class="message-count">{{ props.thread.messageCount }}</span>
        </span>
      </span>
    </button>
  </article>
</template>
