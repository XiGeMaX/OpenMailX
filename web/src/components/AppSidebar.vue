<script setup lang="ts">
import {
  Archive,
  CalendarDays,
  ContactRound,
  FilePenLine,
  Inbox,
  ListTodo,
  LogOut,
  Mail,
  PenLine,
  Send,
  Settings,
  ShieldAlert,
  ShieldBan,
  Sparkles,
  Trash2,
  UserRound,
  X,
} from "lucide-vue-next";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { animate, m, useMotionValue, useTransform } from "motion-v";
import { aiAssistantFeatureEnabled } from "../ai";
import { avatarImageSource, avatarPresetIcon } from "../avatars";
import { viewportPixelsToLayout } from "../appearance";
import {
  GESTURE_DISMISS_SPRING,
  GESTURE_SETTLE_SPRING,
  motionPointFromViewport,
  shouldReduceMotion,
} from "../motion";
import { loadThreads, pendingApprovals, state } from "../workspace";
import {
  GestureVelocityTracker,
  constrainWithRubberBand,
  resolveTouchGestureAxis,
  shouldCommitGesture,
  type TouchGestureAxis,
} from "../touchGestures";
import LockableBrandMark from "./LockableBrandMark.vue";
import MotionTabSlider from "./MotionTabSlider.vue";
import type { ViewMode } from "../types";

const { t, locale } = useI18n();
const props = defineProps<{ mode: ViewMode; open: boolean }>();
const emit = defineEmits<{
  "update:mode": [mode: ViewMode];
  compose: [];
  dailyDigest: [];
  settings: [];
  logout: [];
  close: [];
}>();
const compactQuery =
  typeof window === "undefined" ? undefined : window.matchMedia("(max-width: 980px)");
const compactSidebar = ref(compactQuery?.matches ?? false);
const directionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));
const sidebarX = useMotionValue(
  compactSidebar.value && !props.open ? sidebarClosedX() : 0,
);
const sidebarScrimOpacity = useTransform(sidebarX, (value) => {
  const closed = sidebarClosedX();
  return Math.max(0, 1 - Math.abs(value / Math.max(1, Math.abs(closed))));
});
let animation: ReturnType<typeof animate> | undefined;
let pointerId: number | null = null;
let dragStartX = 0;
let dragStartY = 0;
let dragBaseX = 0;
let gestureAxis: TouchGestureAxis = null;
let settleSequence = 0;
let suppressClickUntil = 0;
const velocityTracker = new GestureVelocityTracker();

const modes = computed(() => [
  { id: "mail" as ViewMode, label: t("nav.mail"), icon: Mail, count: () => state.bootstrap.unread },
  { id: "calendar" as ViewMode, label: t("nav.calendar"), icon: CalendarDays, count: () => 0 },
  { id: "contacts" as ViewMode, label: t("nav.contacts"), icon: ContactRound, count: () => 0 },
  { id: "tasks" as ViewMode, label: t("nav.tasks"), icon: ListTodo, count: () => state.bootstrap.openTasks },
]);

const folders = computed(() => [
  { role: "inbox", label: t("folders.inbox"), icon: Inbox },
  { role: "sent", label: t("folders.sent"), icon: Send },
  { role: "drafts", label: t("folders.drafts"), icon: FilePenLine },
  { role: "archive", label: t("folders.archive"), icon: Archive },
  { role: "junk", label: t("folders.junk"), icon: ShieldBan },
  { role: "trash", label: t("folders.trash"), icon: Trash2 },
]);

const currentAvatarImage = computed(() => avatarImageSource(state.currentUser?.avatar));
const currentAvatarIcon = computed(() => avatarPresetIcon(state.currentUser?.avatar));

const selectedFolder = computed(() =>
  !state.mailScope.folderId && !state.mailScope.accountId ? state.mailScope.role || "inbox" : "",
);
const dailyDigestEnabled = computed(() => aiAssistantFeatureEnabled("dailySummary"));

function sidebarClosedX(): number {
  const element =
    typeof document === "undefined"
      ? null
      : document.querySelector<HTMLElement>(".sidebar");
  const width = element?.getBoundingClientRect().width || 236;
  return -(width + 16) * directionMultiplier.value;
}

function animateSidebar(
  target: number,
  velocity = 0,
  spring: typeof GESTURE_SETTLE_SPRING | typeof GESTURE_DISMISS_SPRING = GESTURE_SETTLE_SPRING,
): ReturnType<typeof animate> {
  animation?.stop();
  animation = animate(
    sidebarX,
    target,
    shouldReduceMotion()
      ? { duration: 0.01 }
      : { ...spring, velocity },
  );
  return animation;
}

function pointerDown(event: PointerEvent): void {
  if (
    !compactSidebar.value ||
    event.button !== 0 ||
    pointerId !== null
  ) {
    return;
  }
  pointerId = event.pointerId;
  dragStartX = event.clientX;
  dragStartY = event.clientY;
  gestureAxis = null;
  suppressClickUntil = 0;
  velocityTracker.reset(event.clientX, performance.now());
}

function pointerMove(event: PointerEvent): void {
  if (event.pointerId !== pointerId) return;
  velocityTracker.sample(event.clientX, performance.now());
  if (!gestureAxis) {
    const deltaX = viewportPixelsToLayout(event.clientX - dragStartX);
    const deltaY = viewportPixelsToLayout(event.clientY - dragStartY);
    gestureAxis = resolveTouchGestureAxis(deltaX, deltaY);
    if (!gestureAxis) return;
    if (gestureAxis !== "horizontal") {
      pointerId = null;
      gestureAxis = null;
      return;
    }
    animation?.stop();
    animation = undefined;
    settleSequence += 1;
    dragBaseX = sidebarX.get();
    dragStartX = event.clientX;
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
    return;
  }
  if (gestureAxis !== "horizontal") return;
  if (event.cancelable) event.preventDefault();
  const closed = sidebarClosedX();
  sidebarX.set(constrainWithRubberBand(
    dragBaseX + viewportPixelsToLayout(event.clientX - dragStartX),
    Math.min(0, closed),
    Math.max(0, closed),
    0.14,
  ));
}

function finishPointer(event: PointerEvent, cancelled = false): void {
  if (event.pointerId !== pointerId) return;
  const velocity = cancelled
    ? 0
    : viewportPixelsToLayout(velocityTracker.velocityAt(performance.now()));
  pointerId = null;
  if ((event.currentTarget as HTMLElement).hasPointerCapture(event.pointerId)) {
    (event.currentTarget as HTMLElement).releasePointerCapture(event.pointerId);
  }
  if (gestureAxis !== "horizontal") {
    gestureAxis = null;
    return;
  }
  gestureAxis = null;
  suppressClickUntil = performance.now() + 150;
  const closed = sidebarClosedX();
  const current = sidebarX.get();
  const close = !cancelled && shouldCommitGesture({
    offset: -current * directionMultiplier.value,
    velocity: -velocity * directionMultiplier.value,
    distanceThreshold: Math.max(68, Math.abs(closed) * 0.34),
    velocityThreshold: 620,
    cancelVelocityThreshold: 220,
  });
  if (!close) {
    animateSidebar(0, velocity);
    return;
  }
  const sequence = ++settleSequence;
  const controls = animateSidebar(closed, velocity, GESTURE_DISMISS_SPRING);
  void controls.finished.then(() => {
    if (sequence === settleSequence && props.open) emit("close");
  }).catch(() => undefined);
}

function blockSwipeClick(event: MouseEvent): void {
  if (performance.now() > suppressClickUntil) return;
  suppressClickUntil = 0;
  event.preventDefault();
  event.stopPropagation();
}

function switchMode(mode: ViewMode): void {
  emit("update:mode", mode);
  emit("close");
}

async function chooseFolder(role: string, accountId = ""): Promise<void> {
  state.mailScope.accountId = accountId;
  state.mailScope.folderId = "";
  state.mailScope.role = role;
  state.mailScope.view = "";
  state.selectedThreadId = "";
  state.selectedThread = null;
  emit("update:mode", "mail");
  await loadThreads();
  emit("close");
}

function handleCompactChange(event: MediaQueryListEvent): void {
  compactSidebar.value = event.matches;
}

watch(
  () => props.open,
  (open) => {
    settleSequence += 1;
    animation?.stop();
    if (!compactSidebar.value) {
      sidebarX.set(0);
      return;
    }
    const target = open ? 0 : sidebarClosedX();
    if (Math.abs(sidebarX.get() - target) < 1) return;
    animateSidebar(target, 0, open ? GESTURE_SETTLE_SPRING : GESTURE_DISMISS_SPRING);
  },
);

watch(compactSidebar, (compact) => {
  settleSequence += 1;
  animation?.stop();
  if (!compact) {
    sidebarX.set(0);
    return;
  }
  sidebarX.set(props.open ? 0 : sidebarClosedX());
});

watch(directionMultiplier, () => {
  if (!compactSidebar.value) {
    sidebarX.set(0);
    return;
  }
  sidebarX.set(props.open ? 0 : sidebarClosedX());
});

onMounted(() => {
  compactQuery?.addEventListener("change", handleCompactChange);
  sidebarX.set(!compactSidebar.value || props.open ? 0 : sidebarClosedX());
});

onBeforeUnmount(() => {
  compactQuery?.removeEventListener("change", handleCompactChange);
  animation?.stop();
  pointerId = null;
});
</script>

<template>
  <m.aside
    layout-root
    class="sidebar"
    :class="{ 'is-open': props.open }"
    :transformPagePoint="motionPointFromViewport"
    :style="{ x: sidebarX }"
    :aria-label="t('sidebar.mainNavigation')"
    @pointerdown="pointerDown"
    @pointermove="pointerMove"
    @pointerup="finishPointer"
    @pointercancel="finishPointer($event, true)"
    @click.capture="blockSwipeClick"
  >
    <header class="sidebar__brand-row">
      <div class="brand">
        <LockableBrandMark />
        <a class="brand__home" href="#" @click.prevent="switchMode('mail')">OpenMailX</a>
      </div>
      <button class="icon-button sidebar__mobile-close" type="button" :aria-label="t('sidebar.closeNavigation')" @click="emit('close')">
        <X :size="18" />
      </button>
    </header>

    <button class="compose-button" type="button" @click="emit('compose'); emit('close')">
      <PenLine :size="17" :stroke-width="2.2" />
      <span>{{ t("actions.compose") }}</span>
      <kbd>C</kbd>
    </button>

    <button
      v-if="dailyDigestEnabled"
      class="sidebar-daily-digest"
      type="button"
      @click="emit('dailyDigest'); emit('close')"
    >
      <span><Sparkles :size="16" /></span>
      <span>
        <strong>{{ t("daily.sidebarTitle") }}</strong>
        <small>{{ t("daily.sidebarNote") }}</small>
      </span>
    </button>

    <nav class="sidebar__section" :aria-label="t('sidebar.applications')">
      <button
        v-for="item in modes"
        :key="item.id"
        class="nav-row"
        :class="{ 'is-active': props.mode === item.id }"
        type="button"
        @click="switchMode(item.id)"
      >
        <component :is="item.icon" :size="18" :stroke-width="props.mode === item.id ? 2.25 : 1.8" />
        <span>{{ item.label }}</span>
        <span v-if="item.count() > 0" class="nav-count">{{ item.count() > 99 ? "99+" : item.count() }}</span>
        <MotionTabSlider
          :active="props.mode === item.id"
          layout-id="sidebar-mode-slider"
          border-radius="var(--radius-sm)"
        />
      </button>
    </nav>

    <div class="sidebar__heading">
      <span>{{ t("sidebar.mailbox") }}</span>
    </div>
    <nav class="sidebar__section sidebar__section--folders" :aria-label="t('sidebar.mailFolders')">
      <button
        v-for="folder in folders"
        :key="folder.role"
        class="nav-row nav-row--folder"
        :class="{ 'is-active': props.mode === 'mail' && selectedFolder === folder.role }"
        type="button"
        @click="chooseFolder(folder.role)"
      >
        <component :is="folder.icon" :size="17" :stroke-width="1.8" />
        <span>{{ folder.label }}</span>
        <MotionTabSlider
          :active="props.mode === 'mail' && selectedFolder === folder.role"
          layout-id="sidebar-folder-slider"
          border-radius="var(--radius-sm)"
        />
      </button>
    </nav>

    <div class="sidebar__spacer"></div>

    <button
      v-if="pendingApprovals.length"
      class="approval-callout"
      type="button"
      @click="emit('settings'); emit('close')"
    >
      <span class="approval-callout__icon"><ShieldAlert :size="17" /></span>
      <span><strong>{{ t("sidebar.approvalsWaiting", { count: pendingApprovals.length }) }}</strong><small>{{ t("sidebar.approvalsSource") }}</small></span>
      <span class="approval-callout__pulse"></span>
    </button>

    <footer class="sidebar__footer">
      <div class="sidebar-account">
        <button class="profile-button" type="button" @click="emit('settings'); emit('close')">
          <span class="profile-avatar">
            <img v-if="currentAvatarImage" :src="currentAvatarImage" alt="" />
            <component :is="currentAvatarIcon" v-else-if="currentAvatarIcon" :size="17" />
            <UserRound v-else :size="17" />
          </span>
          <span class="profile-button__copy">
            <strong>{{ state.currentUser?.name || t("sidebar.localUser") }}</strong>
            <small>{{ state.currentUser?.role === "admin" ? t("sidebar.admin") : state.currentUser?.username || t("sidebar.localServiceConnected") }}</small>
          </span>
          <Settings :size="17" />
        </button>
        <button class="icon-button sidebar-logout" type="button" :aria-label="t('sidebar.logout')" :title="t('sidebar.logout')" @click="emit('logout')">
          <LogOut :size="16" />
        </button>
      </div>
    </footer>
  </m.aside>
  <Transition name="scrim">
    <m.button
      v-if="props.open"
      class="sidebar-mobile-scrim"
      :style="{ opacity: sidebarScrimOpacity }"
      type="button"
      :aria-label="t('sidebar.closeNavigation')"
      @click="emit('close')"
    ></m.button>
  </Transition>
</template>
