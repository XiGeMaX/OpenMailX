<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { useI18n } from "vue-i18n";
import { animate } from "motion-v";
import { Archive, Flag, Inbox, RotateCcw, Star, Trash2 } from "lucide-vue-next";
import type { Thread } from "../types";
import { viewportPixelsToLayout } from "../appearance";
import { avatarTone, initials, relativeTime } from "../format";
import { shouldReduceMotion } from "../motion";
import {
  activateSwipeReveal,
  deactivateSwipeReveal,
  resolveTouchGestureAxis,
  type TouchGestureAxis,
} from "../touchGestures";
import MotionTabSlider from "./MotionTabSlider.vue";

const SWIPE_REVEAL_DISTANCE = 96;
const SWIPE_OPEN_THRESHOLD = 44;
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
const revealedAction = ref<"start" | "end" | null>(null);
const directionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));
let pointerId: number | null = null;
let startX = 0;
let startY = 0;
let baseOffset = 0;
let gestureAxis: TouchGestureAxis = null;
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
  if (event.button !== 0 || pointerId !== null) return;
  animation?.stop();
  pointerId = event.pointerId;
  startX = event.clientX;
  startY = event.clientY;
  baseOffset = offset.value;
  gestureAxis = null;
  suppressClick = false;
  dragging.value = false;
}

function pointerMove(event: PointerEvent): void {
  if (event.pointerId !== pointerId) return;
  const deltaX = viewportPixelsToLayout(event.clientX - startX);
  const deltaY = viewportPixelsToLayout(event.clientY - startY);
  if (!gestureAxis) {
    gestureAxis = resolveTouchGestureAxis(deltaX, deltaY);
    if (!gestureAxis) return;
    if (gestureAxis === "vertical") {
      suppressClick = true;
      pointerId = null;
      return;
    }
    dragging.value = true;
    row.value?.setPointerCapture(event.pointerId);
  }
  if (gestureAxis !== "horizontal") return;
  if (event.cancelable) event.preventDefault();
  const logicalDelta = deltaX * directionMultiplier.value;
  offset.value = rubberband(
    baseOffset + logicalDelta,
    SWIPE_REVEAL_DISTANCE,
  );
}

function animateOffset(target: number): void {
  if (!row.value) return;
  const reduceMotion = shouldReduceMotion();
  animation = animate(
    row.value,
    { transform: `translate3d(${target * directionMultiplier.value}px, 0, 0)` },
    reduceMotion
      ? { duration: 0.01 }
      : { type: "spring", bounce: 0.12, duration: 0.3 },
  );
  offset.value = target;
}

function closeReveal(): void {
  revealedAction.value = null;
  animateOffset(0);
  deactivateSwipeReveal(closeReveal);
}

function settleReveal(): void {
  if (offset.value >= SWIPE_OPEN_THRESHOLD) {
    revealedAction.value = "start";
    activateSwipeReveal(closeReveal);
    animateOffset(SWIPE_REVEAL_DISTANCE);
    return;
  }
  if (offset.value <= -SWIPE_OPEN_THRESHOLD) {
    revealedAction.value = "end";
    activateSwipeReveal(closeReveal);
    animateOffset(-SWIPE_REVEAL_DISTANCE);
    return;
  }
  closeReveal();
}

function finishPointer(event: PointerEvent, cancelled = false): void {
  if (event.pointerId !== pointerId) return;
  pointerId = null;
  dragging.value = false;
  if (row.value?.hasPointerCapture?.(event.pointerId)) {
    row.value.releasePointerCapture(event.pointerId);
  }
  if (gestureAxis === "horizontal") {
    suppressClick = true;
    if (cancelled) closeReveal();
    else settleReveal();
  }
  gestureAxis = null;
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

function executeAction(side: "start" | "end"): void {
  if (revealedAction.value !== side) return;
  closeReveal();
  emitSwipeAction(side);
}

function pointerUp(event: PointerEvent): void {
  finishPointer(event);
}

function pointerCancel(event: PointerEvent): void {
  finishPointer(event, true);
}

function click(event: MouseEvent): void {
  if (suppressClick && event.detail !== 0) {
    suppressClick = false;
    return;
  }
  suppressClick = false;
  if (revealedAction.value) {
    closeReveal();
    return;
  }
  emit("select");
}

onBeforeUnmount(() => {
  animation?.stop();
  deactivateSwipeReveal(closeReveal);
});
</script>

<template>
  <article class="thread-row-wrap" :class="{ 'is-selected': props.selected }">
    <button
      class="thread-swipe-action"
      :class="[
        startAction.className,
        {
          'is-visible': offset > 12,
          'is-revealed': revealedAction === 'start',
        },
      ]"
      type="button"
      :tabindex="revealedAction === 'start' ? 0 : -1"
      :aria-hidden="revealedAction === 'start' ? undefined : 'true'"
      :aria-label="startAction.label"
      @click.stop="executeAction('start')"
    >
      <component :is="startAction.icon" :size="19" />
      <span>{{ startAction.label }}</span>
    </button>
    <button
      class="thread-swipe-action"
      :class="[
        endAction.className,
        {
          'is-visible': offset < -12,
          'is-revealed': revealedAction === 'end',
        },
      ]"
      type="button"
      :tabindex="revealedAction === 'end' ? 0 : -1"
      :aria-hidden="revealedAction === 'end' ? undefined : 'true'"
      :aria-label="endAction.label"
      @click.stop="executeAction('end')"
    >
      <component :is="endAction.icon" :size="19" />
      <span>{{ endAction.label }}</span>
    </button>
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
      @pointercancel="pointerCancel"
      @click="click"
      @keydown.esc.stop="closeReveal"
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
