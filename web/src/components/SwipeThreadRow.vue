<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { useI18n } from "vue-i18n";
import { animate, m, useMotionValue, useTransform } from "motion-v";
import { Archive, Flag, Inbox, RotateCcw, Star, Trash2 } from "lucide-vue-next";
import type { Thread } from "../types";
import { viewportPixelsToLayout } from "../appearance";
import { avatarTone, initials, relativeTime } from "../format";
import { GESTURE_SETTLE_SPRING, shouldReduceMotion } from "../motion";
import {
  GestureVelocityTracker,
  activateSwipeReveal,
  constrainWithRubberBand,
  deactivateSwipeReveal,
  resolveTouchGestureAxis,
  shouldCommitGesture,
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
const dragging = ref(false);
const revealedAction = ref<"start" | "end" | null>(null);
const directionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));
const offset = useMotionValue(0);
const translateX = useTransform(offset, (value) => value * directionMultiplier.value);
const startActionOpacity = useTransform(offset, [0, 28], [0, 1]);
const endActionOpacity = useTransform(offset, [-28, 0], [1, 0]);
const startActionScale = useTransform(offset, [0, 28], [0.82, 1]);
const endActionScale = useTransform(offset, [-28, 0], [1, 0.82]);
const velocityTracker = new GestureVelocityTracker();
let pointerId: number | null = null;
let startX = 0;
let startY = 0;
let baseOffset = 0;
let gestureAxis: TouchGestureAxis = null;
let animation: ReturnType<typeof animate> | undefined;
let suppressClickUntil = 0;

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

function pointerDown(event: PointerEvent): void {
  if (event.button !== 0 || pointerId !== null) return;
  pointerId = event.pointerId;
  startX = event.clientX;
  startY = event.clientY;
  gestureAxis = null;
  suppressClickUntil = 0;
  dragging.value = false;
  velocityTracker.reset(event.clientX, performance.now());
}

function pointerMove(event: PointerEvent): void {
  if (event.pointerId !== pointerId) return;
  velocityTracker.sample(event.clientX, performance.now());
  const deltaX = viewportPixelsToLayout(event.clientX - startX);
  const deltaY = viewportPixelsToLayout(event.clientY - startY);
  if (!gestureAxis) {
    gestureAxis = resolveTouchGestureAxis(deltaX, deltaY);
    if (!gestureAxis) return;
    if (gestureAxis === "vertical") {
      suppressClickUntil = performance.now() + 150;
      pointerId = null;
      return;
    }
    animation?.stop();
    animation = undefined;
    baseOffset = offset.get();
    startX = event.clientX;
    startY = event.clientY;
    dragging.value = true;
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
    return;
  }
  if (gestureAxis !== "horizontal") return;
  if (event.cancelable) event.preventDefault();
  const logicalDelta = deltaX * directionMultiplier.value;
  offset.set(constrainWithRubberBand(
    baseOffset + logicalDelta,
    -SWIPE_REVEAL_DISTANCE,
    SWIPE_REVEAL_DISTANCE,
    0.28,
  ));
}

function animateOffset(target: number, velocity = 0): void {
  animation?.stop();
  const reduceMotion = shouldReduceMotion();
  animation = animate(
    offset,
    target,
    reduceMotion
      ? { duration: 0.01 }
      : { ...GESTURE_SETTLE_SPRING, velocity },
  );
}

function closeReveal(velocity = 0): void {
  revealedAction.value = null;
  animateOffset(0, velocity);
  deactivateSwipeReveal(closeReveal);
}

function settleReveal(velocity: number): void {
  const current = offset.get();
  const side = Math.abs(current) > 0.5
    ? (current > 0 ? "start" : "end")
    : (velocity >= 0 ? "start" : "end");
  const sideSign = side === "start" ? 1 : -1;
  const commit = shouldCommitGesture({
    offset: current * sideSign,
    velocity: velocity * sideSign,
    distanceThreshold: SWIPE_OPEN_THRESHOLD,
    velocityThreshold: 620,
    cancelVelocityThreshold: 180,
  });
  if (commit) {
    revealedAction.value = side;
    activateSwipeReveal(closeReveal);
    animateOffset(sideSign * SWIPE_REVEAL_DISTANCE, velocity);
    return;
  }
  closeReveal(velocity);
}

function finishPointer(event: PointerEvent, cancelled = false): void {
  if (event.pointerId !== pointerId) return;
  const now = performance.now();
  const velocity =
    cancelled
      ? 0
      : viewportPixelsToLayout(velocityTracker.velocityAt(now)) * directionMultiplier.value;
  pointerId = null;
  dragging.value = false;
  const target = event.currentTarget as HTMLElement;
  if (target.hasPointerCapture?.(event.pointerId)) {
    target.releasePointerCapture(event.pointerId);
  }
  if (gestureAxis === "horizontal") {
    suppressClickUntil = performance.now() + 150;
    if (cancelled) closeReveal(0);
    else settleReveal(velocity);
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
  if (event.detail !== 0 && performance.now() <= suppressClickUntil) {
    suppressClickUntil = 0;
    return;
  }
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
    <m.button
      class="thread-swipe-action"
      :class="[
        startAction.className,
        { 'is-revealed': revealedAction === 'start' },
      ]"
      :style="{ opacity: startActionOpacity }"
      type="button"
      :tabindex="revealedAction === 'start' ? 0 : -1"
      :aria-hidden="revealedAction === 'start' ? undefined : 'true'"
      :aria-label="startAction.label"
      @click.stop="executeAction('start')"
    >
      <m.span :style="{ scale: startActionScale }"><component :is="startAction.icon" :size="19" /></m.span>
      <span>{{ startAction.label }}</span>
    </m.button>
    <m.button
      class="thread-swipe-action"
      :class="[
        endAction.className,
        { 'is-revealed': revealedAction === 'end' },
      ]"
      :style="{ opacity: endActionOpacity }"
      type="button"
      :tabindex="revealedAction === 'end' ? 0 : -1"
      :aria-hidden="revealedAction === 'end' ? undefined : 'true'"
      :aria-label="endAction.label"
      @click.stop="executeAction('end')"
    >
      <m.span :style="{ scale: endActionScale }"><component :is="endAction.icon" :size="19" /></m.span>
      <span>{{ endAction.label }}</span>
    </m.button>
    <m.button
      class="thread-row"
      :class="{ 'is-unread': !props.thread.isRead, 'is-dragging': dragging }"
      type="button"
      :style="{
        '--account-color': props.accountColor,
        '--choice-soft': props.accountColor,
        x: translateX,
      }"
      @pointerdown="pointerDown"
      @pointermove="pointerMove"
      @pointerup="pointerUp"
      @pointercancel="pointerCancel"
      @click="click"
      @keydown.esc.stop="closeReveal()"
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
    </m.button>
  </article>
</template>
