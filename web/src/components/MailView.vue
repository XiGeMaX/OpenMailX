<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { useI18n } from "vue-i18n";
import { animate, m, useMotionValue, useTransform } from "motion-v";
import {
  Archive,
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  Check,
  CheckCheck,
  CircleAlert,
  Copy,
  FileText,
  Flag,
  Globe2,
  HardDrive,
  Inbox,
  Languages,
  LoaderCircle,
  MailOpen,
  MoreHorizontal,
  Paperclip,
  PenLine,
  Reply,
  RotateCcw,
  Search,
  Server,
  ShieldBan,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Star,
  Trash2,
  X,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import MotionTabSlider from "./MotionTabSlider.vue";
import SwipeThreadRow from "./SwipeThreadRow.vue";
import UiSelect from "./UiSelect.vue";
import {
  aiAssistantFeatureEnabled,
  aiAssistantReady,
  aiOutputLanguageOptions,
  defaultResultLanguage,
  runAIAssistantAction,
} from "../ai";
import { api, copyText, isDesktopRuntime, openMailExternalURL } from "../api";
import {
  MAIL_PANE_WIDTH_DEFAULT,
  MAIL_PANE_WIDTH_MAX,
  MAIL_PANE_WIDTH_MIN,
  mailPaneWidth,
  setMailPaneWidth,
  viewportPixelsToLayout,
} from "../appearance";
import { hasOpenDialog } from "../dialogFocus";
import {
  prepareMailContent,
  type PreparedMailContent,
} from "../mailContent";
import {
  addToast,
  deleteThreadForever,
  emptyTrash,
  errorMessage,
  isRemoteMailProvider,
  loadThreads,
  markAllThreadsRead,
  restoreThread,
  saveSpamFilter,
  selectThread,
  state,
  syncAccount,
  updateThread,
} from "../workspace";
import { avatarTone, fileSize, formatList, fullDate, initials } from "../format";
import {
  GESTURE_SETTLE_SPRING,
  MOTION_EASE_OUT,
  motionPointFromViewport,
  shouldReduceMotion,
} from "../motion";
import { shortcutLabel } from "../platform";
import {
  GestureVelocityTracker,
  closeActiveSwipeReveal,
  constrainWithRubberBand,
  pullRefreshDistance,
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
  Attachment,
  ComposeInitial,
  Message,
  SpamFilterSettings,
  Thread,
  ThreadDetail,
} from "../types";

const { t, locale } = useI18n();
const searchShortcut = shortcutLabel("K");
const emit = defineEmits<{
  compose: [];
  reply: [payload: ComposeInitial];
  settings: [];
}>();
const compactSearchMedia = "(max-width: 760px)";
const PULL_SYNC_THRESHOLD = 56;
const PULL_SYNC_REST_DISTANCE = 42;
let compactSearchQuery: MediaQueryList | undefined =
  typeof window === "undefined" ? undefined : window.matchMedia(compactSearchMedia);
const compactSearch = ref(compactSearchQuery?.matches ?? false);
const mobileSearchExpanded = ref(Boolean(state.searchQuery.trim()));
const searchInput = ref<HTMLInputElement>();
const threadList = ref<HTMLElement>();
const reader = ref<HTMLElement>();
const workspaceElement = ref<HTMLElement>();
const workspaceWidth = ref(1000);
const resizingPane = ref(false);
const downloadingAttachmentId = ref("");
const deleteTarget = ref<Thread | null>(null);
const permanentDeleteTarget = ref<Thread | null>(null);
const emptyTrashOpen = shallowRef(false);
const deleteChoice = ref<"local" | "server">("local");
const deletingThread = ref(false);
const permanentBusy = shallowRef(false);
const mailActionBusy = shallowRef(false);
const markingAllRead = ref(false);
const aiSummary = ref("");
const aiReaderError = ref("");
const aiReaderAction = ref<AIAssistantAction | "">("");
const readerTranslation = ref("");
const readerTranslationError = ref("");
const readerTranslationBusy = ref(false);
const remoteContentOverrideThreadID = shallowRef("");
type PullSyncPhase = "idle" | "pulling" | "ready" | "syncing" | "complete" | "error";
const pullSyncPhase = ref<PullSyncPhase>("idle");
const pullDistance = useMotionValue(0);
const pullHeight = useTransform(pullDistance, (value) => `${Math.max(0, value)}px`);
const pullContentOpacity = useTransform(pullDistance, [0, 22], [0, 1]);
const pullContentScale = useTransform(pullDistance, [0, 22], [0.8, 1]);
type MailSortOrder = "newest" | "oldest";
const MAIL_SORT_STORAGE_KEY = "openmailx-mail-sort";
const storedMailSort =
  typeof window === "undefined"
    ? "newest"
    : window.localStorage.getItem(MAIL_SORT_STORAGE_KEY);
const sortOrder = ref<MailSortOrder>(
  storedMailSort === "oldest" ? "oldest" : "newest",
);
let searchTimer: number | undefined;
let workspaceResizeObserver: ResizeObserver | undefined;
let panePointerId: number | null = null;
let paneStartX = 0;
let paneStartWidth = MAIL_PANE_WIDTH_DEFAULT;
let pullTouchIdentifier: number | null = null;
let pullStartX = 0;
let pullStartY = 0;
let pullBaseDistance = 0;
let pullGestureAxis: TouchGestureAxis = null;
let pullResetTimer: number | undefined;
let pullAnimation: ReturnType<typeof animate> | undefined;
let pullSyncSequence = 0;
const pullVelocityTracker = new GestureVelocityTracker();
let readerAnimation: ReturnType<typeof animate> | undefined;
let readerGesturePointerId: number | null = null;
let readerGestureStartX = 0;
let readerGestureStartY = 0;
let readerGestureBaseX = 0;
let readerGestureAxis: TouchGestureAxis = null;
let readerGestureSequence = 0;
let readerSuppressClickUntil = 0;
const readerVelocityTracker = new GestureVelocityTracker();
const mailSearchTransition = {
  height: { duration: 0.24, ease: MOTION_EASE_OUT },
  opacity: { duration: 0.14, ease: MOTION_EASE_OUT },
} as const;

const accountById = computed(() => new Map(state.accounts.map((account) => [account.id, account])));
const directionMultiplier = computed(() => (locale.value === "ar-SA" ? -1 : 1));
const readerX = useMotionValue(
  typeof window !== "undefined" && compactSearch.value && !state.selectedThreadId
    ? window.innerWidth * directionMultiplier.value
    : 0,
);
const mailPaneBounds = computed(() => {
  const available = workspaceWidth.value - 340;
  const minimum = Math.min(MAIL_PANE_WIDTH_MIN, Math.max(220, available));
  const maximum = Math.max(minimum, Math.min(MAIL_PANE_WIDTH_MAX, available));
  return { min: minimum, max: maximum };
});
const renderedMailPaneWidth = computed(() =>
  Math.min(
    mailPaneBounds.value.max,
    Math.max(mailPaneBounds.value.min, mailPaneWidth.value),
  ),
);
const connectionByAccount = computed(
  () => new Map(state.connections.map((connection) => [connection.accountId, connection])),
);
const folderById = computed(() => new Map(state.folders.map((folder) => [folder.id, folder])));
const selectedAccount = computed(() => (state.mailScope.accountId ? accountById.value.get(state.mailScope.accountId) : undefined));
const inboxScope = computed(
  () => state.mailScope.role === "inbox" && !state.mailScope.folderId,
);
const pullSyncLabel = computed(() => {
  switch (pullSyncPhase.value) {
    case "ready":
      return t("mail.pullSync.release");
    case "syncing":
      return t("mail.pullSync.syncing");
    case "complete":
      return t("mail.pullSync.complete");
    case "error":
      return t("mail.pullSync.error");
    default:
      return t("mail.pullSync.pull");
  }
});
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
const sortOptions = computed(() => [
  { value: "newest" as const, label: t("mail.newestFirst") },
  { value: "oldest" as const, label: t("mail.oldestFirst") },
]);
const sortedThreads = computed(() => {
  const direction = sortOrder.value === "oldest" ? 1 : -1;
  return [...state.threads].sort((left, right) => {
    const timeDifference =
      (new Date(left.contentAt).getTime() - new Date(right.contentAt).getTime()) *
      direction;
    return timeDifference || left.id.localeCompare(right.id) * direction;
  });
});
const readerMoreOptions = computed(() => [
  {
    value: "markUnread",
    label: t("mail.actions.markUnread"),
    disabled: state.selectedThread?.thread.isRead !== true,
  },
  {
    value: "markRead",
    label: t("mail.actions.markRead"),
    disabled: state.selectedThread?.thread.isRead === true,
  },
]);
const scopeRole = computed(() => {
  if (state.mailScope.folderId) {
    return folderById.value.get(state.mailScope.folderId)?.role ?? state.mailScope.role ?? "inbox";
  }
  return state.mailScope.role || "inbox";
});
const selectedRole = computed(() =>
  selected.value ? folderById.value.get(selected.value.thread.folderId)?.role ?? "" : "",
);
const isTrashScope = computed(() => scopeRole.value === "trash");
const isJunkScope = computed(() => scopeRole.value === "junk");
const supportsMarkAllRead = computed(
  () => !["trash", "junk", "drafts"].includes(scopeRole.value),
);
const emptyState = computed(() => {
  if (state.searchQuery) {
    return { icon: Search, title: "mail.noSearchTitle", body: "mail.noSearchBody" };
  }
  if (isTrashScope.value) {
    return { icon: Trash2, title: "mail.empty.trashTitle", body: "mail.empty.trashBody" };
  }
  if (isJunkScope.value) {
    return { icon: ShieldBan, title: "mail.empty.junkTitle", body: "mail.empty.junkBody" };
  }
  return { icon: Inbox, title: "mail.emptyTitle", body: "mail.emptyBody" };
});
const deleteTargetSupportsServer = computed(() =>
  deleteTarget.value ? supportsServerDelete(deleteTarget.value) : false,
);
const deleteConfirmLabel = computed(() => {
  if (deletingThread.value) return t("mail.delete.deleting");
  return deleteChoice.value === "server" ? t("mail.delete.serverTitle") : t("mail.delete.localTitle");
});
const permanentDialogTitle = computed(() =>
  permanentDeleteTarget.value ? t("mail.permanent.title") : t("mail.permanent.emptyTitle"),
);
const permanentDialogSubject = computed(() =>
  permanentDeleteTarget.value
    ? permanentDeleteTarget.value.subject || t("common.noSubject")
    : t("mail.permanent.emptySubject"),
);
const permanentDialogBody = computed(() =>
  permanentDeleteTarget.value
    ? t("mail.permanent.body")
    : t("mail.permanent.emptyBody"),
);
const aiReady = computed(() => aiAssistantReady());
const aiAutoSummaryEnabled = computed(() => aiAssistantFeatureEnabled("autoSummary"));
const translationReady = computed(() => translationServiceReady());
const resultLanguageLabel = computed(() => {
  const language = defaultResultLanguage();
  const option = aiOutputLanguageOptions.find((item) => item.id === language);
  return option ? t(option.key) : t("compose.ai.language.en");
});
const effectiveMailContentPolicy = computed(() =>
  remoteContentOverrideThreadID.value === selected.value?.thread.id
    ? "allow_all"
    : state.mailContentPolicy,
);
const preparedContentByMessage = computed(() => {
  const prepared = new Map<string, PreparedMailContent>();
  if (!selected.value) return prepared;
  const blockedLabel = t("mail.contentPolicy.blockedImage");
  for (const message of selected.value.messages) {
    if (!message.bodyHtml) continue;
    prepared.set(
      message.id,
      prepareMailContent(
        message.bodyHtml,
        effectiveMailContentPolicy.value,
        blockedLabel,
      ),
    );
  }
  return prepared;
});
const contentPolicySummary = computed(() => {
  let remoteImages = 0;
  let trackers = 0;
  let blockedImages = 0;
  for (const content of preparedContentByMessage.value.values()) {
    remoteImages += content.remoteImages;
    trackers += content.trackers;
    blockedImages += content.blockedImages;
  }
  return { remoteImages, trackers, blockedImages };
});
const contentPolicyOverridden = computed(
  () =>
    remoteContentOverrideThreadID.value === selected.value?.thread.id &&
    state.mailContentPolicy !== "allow_all",
);
const mailSearchVisible = computed(
  () => !compactSearch.value || mobileSearchExpanded.value,
);
const mailSearchSlotMotion = computed(() => {
  if (!compactSearch.value) return { height: "auto", opacity: 1 };
  return mobileSearchExpanded.value
    ? { height: 64, opacity: 1 }
    : { height: 0, opacity: 0 };
});
const showContentPolicyBar = computed(() => {
  if (!selected.value) return false;
  if (contentPolicyOverridden.value) return true;
  if (state.mailContentPolicy === "block_remote") {
    return contentPolicySummary.value.remoteImages > 0;
  }
  if (state.mailContentPolicy === "limit_trackers") {
    return contentPolicySummary.value.trackers > 0;
  }
  return false;
});
const contentPolicyLabel = computed(() => {
  switch (state.mailContentPolicy) {
    case "allow_all":
      return t("settings.security.content.modes.allowAll");
    case "limit_trackers":
      return t("settings.security.content.modes.limitTrackers");
    default:
      return t("settings.security.content.modes.blockRemote");
  }
});
const contentPolicyTooltip = computed(() =>
  contentPolicyOverridden.value
    ? t("mail.contentPolicy.overrideBody", { policy: contentPolicyLabel.value })
    : state.mailContentPolicy === "limit_trackers"
      ? t("mail.contentPolicy.limitedBody", {
          count: contentPolicySummary.value.trackers,
        })
      : t("mail.contentPolicy.blockedBody", {
          count: contentPolicySummary.value.remoteImages,
        }),
);
let aiReaderRequestSequence = 0;
let readerTranslationSequence = 0;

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
  mobileSearchExpanded.value = true;
  nextTick(() => {
    searchInput.value?.focus();
    searchInput.value?.select();
  });
}

function toggleMobileSearch(): void {
  if (!compactSearch.value) {
    focusSearch();
    return;
  }
  if (mobileSearchExpanded.value) {
    mobileSearchExpanded.value = false;
    searchInput.value?.blur();
    return;
  }
  focusSearch();
}

function clearSearch(): void {
  state.searchQuery = "";
  searchInput.value?.focus();
}

function touchById(touches: TouchList, identifier: number): Touch | undefined {
  for (let index = 0; index < touches.length; index += 1) {
    const touch = touches.item(index);
    if (touch?.identifier === identifier) return touch;
  }
  return undefined;
}

function resetPullTouch(): void {
  pullTouchIdentifier = null;
  pullGestureAxis = null;
}

function animatePullDistance(target: number, velocity = 0): void {
  pullAnimation?.stop();
  pullAnimation = animate(
    pullDistance,
    target,
    shouldReduceMotion()
      ? { duration: 0.01 }
      : { ...GESTURE_SETTLE_SPRING, velocity },
  );
}

function collapsePullSyncIndicator(velocity = 0): void {
  window.clearTimeout(pullResetTimer);
  pullResetTimer = undefined;
  pullSyncPhase.value = "idle";
  animatePullDistance(0, velocity);
}

function cancelPullSyncIndicator(): void {
  pullSyncSequence += 1;
  resetPullTouch();
  collapsePullSyncIndicator();
}

function canBeginInboxPull(): boolean {
  return (
    compactSearch.value &&
    inboxScope.value &&
    !state.threadsLoading &&
    (threadList.value?.scrollTop ?? 1) <= 0 &&
    !["pulling", "ready", "syncing"].includes(pullSyncPhase.value)
  );
}

function enabledInboxAccountIds(): string[] {
  const enabledAccounts = new Set(
    state.connections.filter((connection) => connection.enabled).map((connection) => connection.accountId),
  );
  return state.accounts
    .filter(
      (account) =>
        enabledAccounts.has(account.id) &&
        (!state.mailScope.accountId || state.mailScope.accountId === account.id),
    )
    .map((account) => account.id);
}

async function syncInboxFromPull(releaseVelocity = 0): Promise<void> {
  const sequence = ++pullSyncSequence;
  window.clearTimeout(pullResetTimer);
  pullResetTimer = undefined;
  pullSyncPhase.value = "syncing";
  animatePullDistance(PULL_SYNC_REST_DISTANCE, releaseVelocity);
  const accountIds = enabledInboxAccountIds();
  if (accountIds.length > 0) {
    addToast(t("workspace.toast.syncStarted"), "neutral");
  }
  const results = await Promise.all(
    accountIds.map((accountId) => syncAccount(accountId, false)),
  );
  await loadThreads();
  if (sequence !== pullSyncSequence) return;
  pullSyncPhase.value = results.some((result) => !result) ? "error" : "complete";
  pullResetTimer = window.setTimeout(collapsePullSyncIndicator, 720);
}

function handlePullTouchStart(event: TouchEvent): void {
  if (event.touches.length !== 1 || !canBeginInboxPull()) return;
  window.clearTimeout(pullResetTimer);
  pullResetTimer = undefined;
  pullAnimation?.stop();
  pullBaseDistance = pullDistance.get();
  pullSyncPhase.value = "idle";
  const touch = event.touches.item(0);
  if (!touch) return;
  pullTouchIdentifier = touch.identifier;
  pullStartX = touch.clientX;
  pullStartY = touch.clientY;
  pullGestureAxis = null;
  pullVelocityTracker.reset(touch.clientY, performance.now());
}

function handlePullTouchMove(event: TouchEvent): void {
  if (pullTouchIdentifier === null) return;
  if (event.touches.length !== 1) {
    resetPullTouch();
    collapsePullSyncIndicator();
    return;
  }
  const touch = touchById(event.touches, pullTouchIdentifier);
  if (!touch) return;
  pullVelocityTracker.sample(touch.clientY, performance.now());
  const deltaX = viewportPixelsToLayout(touch.clientX - pullStartX);
  const deltaY = viewportPixelsToLayout(touch.clientY - pullStartY);
  if (!pullGestureAxis) {
    if (!canBeginInboxPull()) {
      resetPullTouch();
      return;
    }
    pullGestureAxis = resolveTouchGestureAxis(deltaX, deltaY);
    if (!pullGestureAxis) return;
    if (pullGestureAxis === "horizontal" || deltaY <= 0) {
      resetPullTouch();
      collapsePullSyncIndicator();
      return;
    }
    closeActiveSwipeReveal();
  }
  if (pullGestureAxis !== "vertical" || (threadList.value?.scrollTop ?? 1) > 0) {
    resetPullTouch();
    collapsePullSyncIndicator();
    return;
  }
  if (event.cancelable) event.preventDefault();
  const distance = pullRefreshDistance(deltaY, 104, 0.52, pullBaseDistance);
  pullDistance.set(distance);
  const nextPhase = distance >= PULL_SYNC_THRESHOLD ? "ready" : "pulling";
  if (pullSyncPhase.value !== nextPhase) pullSyncPhase.value = nextPhase;
}

function handlePullTouchEnd(event: TouchEvent): void {
  if (
    pullTouchIdentifier === null ||
    !touchById(event.changedTouches, pullTouchIdentifier)
  ) {
    return;
  }
  const velocity = viewportPixelsToLayout(
    pullVelocityTracker.velocityAt(performance.now()),
  );
  const shouldSync =
    pullGestureAxis === "vertical" &&
    shouldCommitGesture({
      offset: pullDistance.get(),
      velocity,
      distanceThreshold: PULL_SYNC_THRESHOLD,
      velocityThreshold: 650,
      cancelVelocityThreshold: 220,
    });
  resetPullTouch();
  if (shouldSync) void syncInboxFromPull(velocity);
  else collapsePullSyncIndicator(Math.min(0, velocity));
}

function handlePullTouchCancel(): void {
  resetPullTouch();
  collapsePullSyncIndicator(0);
}

function readerClosedX(): number {
  const width = workspaceElement.value?.clientWidth ||
    (typeof window !== "undefined" ? window.innerWidth : 0);
  return width * directionMultiplier.value;
}

function animateReaderX(target: number, velocity = 0): ReturnType<typeof animate> {
  readerAnimation?.stop();
  readerAnimation = animate(
    readerX,
    target,
    shouldReduceMotion()
      ? { duration: 0.01 }
      : { ...GESTURE_SETTLE_SPRING, velocity },
  );
  return readerAnimation;
}

function startReaderGesture(event: PointerEvent): void {
  if (
    !compactSearch.value ||
    !state.selectedThreadId ||
    event.button !== 0 ||
    readerGesturePointerId !== null
  ) {
    return;
  }
  readerGesturePointerId = event.pointerId;
  readerGestureStartX = event.clientX;
  readerGestureStartY = event.clientY;
  readerGestureAxis = null;
  readerSuppressClickUntil = 0;
  readerVelocityTracker.reset(event.clientX, performance.now());
}

function moveReaderGesture(event: PointerEvent): void {
  if (event.pointerId !== readerGesturePointerId) return;
  readerVelocityTracker.sample(event.clientX, performance.now());
  const deltaX = viewportPixelsToLayout(event.clientX - readerGestureStartX);
  const deltaY = viewportPixelsToLayout(event.clientY - readerGestureStartY);
  if (!readerGestureAxis) {
    readerGestureAxis = resolveTouchGestureAxis(deltaX, deltaY);
    if (!readerGestureAxis) return;
    if (readerGestureAxis !== "horizontal") {
      readerGesturePointerId = null;
      readerGestureAxis = null;
      return;
    }
    readerAnimation?.stop();
    readerAnimation = undefined;
    readerGestureSequence += 1;
    readerGestureBaseX = readerX.get();
    readerGestureStartX = event.clientX;
    readerGestureStartY = event.clientY;
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
    return;
  }
  if (event.cancelable) event.preventDefault();
  const closed = readerClosedX();
  const minimum = Math.min(0, closed);
  const maximum = Math.max(0, closed);
  readerX.set(constrainWithRubberBand(
    readerGestureBaseX + deltaX,
    minimum,
    maximum,
    0.12,
  ));
}

function finishReaderGesture(event: PointerEvent, cancelled: boolean): void {
  if (event.pointerId !== readerGesturePointerId) return;
  const rawVelocity =
    cancelled ? 0 : readerVelocityTracker.velocityAt(performance.now());
  const velocity = viewportPixelsToLayout(rawVelocity);
  const sequence = ++readerGestureSequence;
  readerGesturePointerId = null;
  if ((event.currentTarget as HTMLElement).hasPointerCapture(event.pointerId)) {
    (event.currentTarget as HTMLElement).releasePointerCapture(event.pointerId);
  }
  if (readerGestureAxis !== "horizontal") {
    readerGestureAxis = null;
    return;
  }
  readerGestureAxis = null;
  readerSuppressClickUntil = performance.now() + 150;
  const closed = readerClosedX();
  const distance = Math.abs(closed);
  const offset = readerX.get() * directionMultiplier.value;
  const closingVelocity = velocity * directionMultiplier.value;
  const close = !cancelled && shouldCommitGesture({
    offset,
    velocity: closingVelocity,
    distanceThreshold: Math.max(76, distance * 0.3),
    velocityThreshold: 620,
    cancelVelocityThreshold: 220,
  });
  if (!close) {
    animateReaderX(0, velocity);
    return;
  }
  const controls = animateReaderX(closed, velocity);
  void controls.finished.then(() => {
    if (sequence !== readerGestureSequence) return;
    state.selectedThreadId = "";
    state.selectedThread = null;
  }).catch(() => undefined);
}

function blockReaderSwipeClick(event: MouseEvent): void {
  if (performance.now() > readerSuppressClickUntil) return;
  readerSuppressClickUntil = 0;
  event.preventDefault();
  event.stopPropagation();
}

function closeReader(): void {
  if (!compactSearch.value) {
    state.selectedThreadId = "";
    state.selectedThread = null;
    return;
  }
  const closed = readerClosedX();
  if (Math.abs(readerX.get() - closed) < 1) {
    state.selectedThreadId = "";
    state.selectedThread = null;
    return;
  }
  const sequence = ++readerGestureSequence;
  const controls = animateReaderX(closed, 0);
  void controls.finished.then(() => {
    if (sequence !== readerGestureSequence) return;
    state.selectedThreadId = "";
    state.selectedThread = null;
  }).catch(() => undefined);
}

function handleSearchFocusOut(event: FocusEvent): void {
  if (!compactSearch.value || state.searchQuery.trim()) return;
  const next = event.relatedTarget;
  if (next instanceof Element && next.closest(".mail-search-toggle")) return;
  mobileSearchExpanded.value = false;
}

function handleSearchKeydown(event: KeyboardEvent): void {
  if (!compactSearch.value || event.key !== "Escape") return;
  event.preventDefault();
  if (state.searchQuery) {
    state.searchQuery = "";
    return;
  }
  mobileSearchExpanded.value = false;
  searchInput.value?.blur();
}

function handleCompactSearchChange(event: MediaQueryListEvent): void {
  compactSearch.value = event.matches;
  if (!event.matches) cancelPullSyncIndicator();
  mobileSearchExpanded.value = event.matches
    ? Boolean(state.searchQuery.trim())
    : true;
}

const emptyPreparedContent: PreparedMailContent = {
  html: "",
  remoteImages: 0,
  trackers: 0,
  blockedImages: 0,
};

function preparedContent(message: Message): PreparedMailContent {
  return preparedContentByMessage.value.get(message.id) ?? emptyPreparedContent;
}

function handleRichMailLinkClick(event: MouseEvent): void {
  if (!isDesktopRuntime() || !(event.target instanceof Element)) return;
  const link = event.target.closest<HTMLAnchorElement>("a[href]");
  if (!link || !event.currentTarget || !(event.currentTarget instanceof Element) ||
      !event.currentTarget.contains(link)) {
    return;
  }
  event.preventDefault();
  const href = link.getAttribute("href") ?? "";
  if (href) void openMailExternalURL(href);
}

function allowRemoteContentForThread(): void {
  const threadId = selected.value?.thread.id;
  if (threadId) remoteContentOverrideThreadID.value = threadId;
}

function restoreContentPolicy(): void {
  remoteContentOverrideThreadID.value = "";
}

watch(
  () => state.searchQuery,
  (query) => {
    if (query.trim()) mobileSearchExpanded.value = true;
    window.clearTimeout(searchTimer);
    searchTimer = window.setTimeout(() => void loadThreads(), 180);
  },
);

watch(
  () => state.mailScope.view,
  () => void loadThreads(),
);

watch(inboxScope, (isInbox) => {
  if (!isInbox) cancelPullSyncIndicator();
});

watch(
  () => state.selectedThread?.thread.id,
  async () => {
    remoteContentOverrideThreadID.value = "";
    aiReaderRequestSequence += 1;
    readerTranslationSequence += 1;
    aiSummary.value = "";
    aiReaderError.value = "";
    aiReaderAction.value = "";
    readerTranslation.value = "";
    readerTranslationError.value = "";
    readerTranslationBusy.value = false;
    if (!state.selectedThread) return;
    if (aiAutoSummaryEnabled.value) void summarizeThread();
    if (!reader.value) return;
    readerAnimation?.stop();
    const reduceMotion = shouldReduceMotion();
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

watch(
  () => state.mailContentPolicy,
  () => {
    remoteContentOverrideThreadID.value = "";
  },
  { flush: "sync" },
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
  const threadId = state.selectedThread.thread.id;
  const request = ++aiReaderRequestSequence;
  aiReaderAction.value = "summarize";
  aiReaderError.value = "";
  aiSummary.value = "";
  try {
    const result = await runAIAssistantAction({
      action: "summarize",
      subject: state.selectedThread.thread.subject,
      content: selectedThreadAIText(),
    });
    if (request !== aiReaderRequestSequence || state.selectedThread?.thread.id !== threadId) return;
    aiSummary.value = result.content;
  } catch (error) {
    if (request !== aiReaderRequestSequence || state.selectedThread?.thread.id !== threadId) return;
    aiReaderError.value = errorMessage(error);
  } finally {
    if (request === aiReaderRequestSequence) aiReaderAction.value = "";
  }
}

async function draftAIReply(): Promise<void> {
  const thread = state.selectedThread;
  const message = latestMessage.value;
  if (!thread || !message || aiReaderAction.value) return;
  const request = ++aiReaderRequestSequence;
  aiReaderAction.value = "draft_reply";
  aiReaderError.value = "";
  try {
    const result = await runAIAssistantAction({
      action: "draft_reply",
      subject: thread.thread.subject,
      content: selectedThreadAIText(),
    });
    if (request !== aiReaderRequestSequence || state.selectedThread?.thread.id !== thread.thread.id) return;
    emit("reply", {
      accountId: message.accountId,
      to: message.from.address,
      subject: /^re:/i.test(message.subject) ? message.subject : `Re: ${message.subject}`,
      threadId: message.threadId,
      body: result.content,
    });
  } catch (error) {
    if (request !== aiReaderRequestSequence || state.selectedThread?.thread.id !== thread.thread.id) return;
    aiReaderError.value = errorMessage(error);
  } finally {
    if (request === aiReaderRequestSequence) aiReaderAction.value = "";
  }
}

async function copyAISummary(): Promise<void> {
  if (!aiSummary.value) return;
  try {
    await copyText(aiSummary.value);
    addToast(t("actions.copied"), "success");
  } catch {
    addToast(t("settings.access.toast.clipboardUnavailable"), "danger");
  }
}

function closeAISummary(): void {
  aiSummary.value = "";
  aiReaderError.value = "";
}

async function translateThread(): Promise<void> {
  if (!state.selectedThread || readerTranslationBusy.value) return;
  const threadId = state.selectedThread.thread.id;
  const request = ++readerTranslationSequence;
  readerTranslationBusy.value = true;
  readerTranslationError.value = "";
  readerTranslation.value = "";
  try {
    const result = await runTranslation({
      text: selectedThreadAIText(),
      targetLanguage: defaultResultLanguage(),
    });
    if (
      request !== readerTranslationSequence ||
      state.selectedThread?.thread.id !== threadId
    ) {
      return;
    }
    readerTranslation.value = result.translatedText;
  } catch (error) {
    if (
      request !== readerTranslationSequence ||
      state.selectedThread?.thread.id !== threadId
    ) {
      return;
    }
    readerTranslationError.value = errorMessage(error);
  } finally {
    if (request === readerTranslationSequence) readerTranslationBusy.value = false;
  }
}

async function copyReaderTranslation(): Promise<void> {
  if (!readerTranslation.value) return;
  try {
    await copyText(readerTranslation.value);
    addToast(t("actions.copied"), "success");
  } catch {
    addToast(t("settings.access.toast.clipboardUnavailable"), "danger");
  }
}

function closeReaderTranslation(): void {
  readerTranslation.value = "";
  readerTranslationError.value = "";
}

function viewFilter(view: string): void {
  state.mailScope.view = state.mailScope.view === view ? "" : view;
}

async function switchInboxAccount(accountId: string): Promise<void> {
  cancelPullSyncIndicator();
  state.mailScope.accountId = accountId;
  state.mailScope.folderId = "";
  state.mailScope.role = "inbox";
  state.mailScope.view = "";
  state.selectedThreadId = "";
  state.selectedThread = null;
  await loadThreads();
}

async function handleReaderMoreAction(action: string | number): Promise<void> {
  const target = state.selectedThread;
  if (!target) return;
  const isRead = action === "markRead";
  const updated = await updateThread(target.thread.id, { isRead });
  if (!updated) return;
  if (isRead && state.mailScope.view === "unread") await loadThreads();
  addToast(
    t(isRead ? "mail.toast.markedRead" : "mail.toast.markedUnread"),
    "neutral",
  );
}

async function markAllRead(): Promise<void> {
  if (markingAllRead.value) return;
  markingAllRead.value = true;
  try {
    const updated = await markAllThreadsRead();
    if (updated === null) return;
    addToast(
      updated > 0
        ? t("mail.toast.markedAllRead", { count: updated })
        : t("mail.toast.allCaughtUp"),
      updated > 0 ? "success" : "neutral",
    );
  } finally {
    markingAllRead.value = false;
  }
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

function removeThreadFromList(threadId: string): void {
  state.threads = state.threads.filter((item) => item.id !== threadId);
  if (state.selectedThreadId === threadId) {
    state.selectedThreadId = "";
    state.selectedThread = null;
  }
}

async function relocateThread(thread: Thread, role: string): Promise<ThreadDetail | null> {
  const destination = folderForThread(thread, role);
  if (!destination) {
    addToast(t("mail.toast.folderMissing"), "danger");
    return null;
  }
  return updateThread(thread.id, { folderId: destination });
}

async function moveThread(thread: Thread, role: string, label: string): Promise<void> {
  const previousFolder = thread.folderId;
  const updated = await relocateThread(thread, role);
  if (!updated) return;
  removeThreadFromList(thread.id);
  addToast(t("mail.toast.moved", { action: label, subject: thread.subject }), "success", t("actions.undo"), async () => {
    await updateThread(thread.id, { folderId: previousFolder });
    await loadThreads();
  });
}

function deleteBehaviorFor(thread: Thread): "ask" | "local" | "server" {
  const behavior = connectionByAccount.value.get(thread.accountId)?.deleteBehavior;
  return behavior === "local" || behavior === "server" ? behavior : "ask";
}

function requestDelete(thread: Thread): void {
  if (deletingThread.value) return;
  const behavior = deleteBehaviorFor(thread);
  if (behavior === "local") {
    void deleteThread(thread, "local");
    return;
  }
  if (behavior === "server" && supportsServerDelete(thread)) {
    void deleteThread(thread, "server");
    return;
  }
  deleteChoice.value = behavior === "server" && supportsServerDelete(thread) ? "server" : "local";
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
  removeThreadFromList(thread.id);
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

function requestPermanentDelete(thread: Thread): void {
  if (permanentBusy.value) return;
  emptyTrashOpen.value = false;
  permanentDeleteTarget.value = thread;
}

function openEmptyTrashConfirm(): void {
  if (permanentBusy.value) return;
  permanentDeleteTarget.value = null;
  emptyTrashOpen.value = true;
}

function closePermanentDialog(): void {
  if (permanentBusy.value) return;
  permanentDeleteTarget.value = null;
  emptyTrashOpen.value = false;
}

async function confirmPermanentAction(): Promise<void> {
  if (permanentBusy.value || (!permanentDeleteTarget.value && !emptyTrashOpen.value)) return;
  permanentBusy.value = true;
  try {
    const target = permanentDeleteTarget.value;
    const result = target
      ? await deleteThreadForever(target.id)
      : await emptyTrash(state.mailScope.accountId);
    if (!result) return;
    if (result.deleted === 0) {
      addToast(t("mail.toast.trashAlreadyEmpty"), "neutral");
    } else {
      const key = result.serverPending > 0 ? "mail.toast.deletedSyncing" : "mail.toast.deletedForever";
      addToast(t(key, { count: result.deleted }), "success");
    }
    permanentDeleteTarget.value = null;
    emptyTrashOpen.value = false;
  } finally {
    permanentBusy.value = false;
  }
}

async function restoreFromTrash(thread: Thread): Promise<void> {
  if (mailActionBusy.value) return;
  mailActionBusy.value = true;
  try {
    const restored = await restoreThread(thread.id);
    if (!restored) return;
    const trashFolder = folderForThread(thread, "trash");
    addToast(t("mail.toast.restored", { subject: thread.subject }), "success", t("actions.undo"), async () => {
      if (!trashFolder) return;
      await updateThread(thread.id, { folderId: trashFolder, syncToServer: true });
      await loadThreads();
    });
  } finally {
    mailActionBusy.value = false;
  }
}

function cloneSpamFilter(settings: SpamFilterSettings): SpamFilterSettings {
  return {
    enabled: settings.enabled,
    blockedSenders: [...settings.blockedSenders],
    blockedKeywords: [...settings.blockedKeywords],
    allowedSenders: [...settings.allowedSenders],
  };
}

function senderForThread(thread: Thread): string {
  if (state.selectedThread?.thread.id === thread.id) {
    const messages = state.selectedThread.messages;
    return messages[messages.length - 1]?.from.address.trim().toLowerCase() ?? "";
  }
  return thread.participants[0]?.address.trim().toLowerCase() ?? "";
}

function senderRuleMatches(address: string, rawRule: string): boolean {
  const rule = rawRule.trim().toLowerCase();
  if (!address || !rule) return false;
  return rule.startsWith("@") ? address.endsWith(rule) : address === rule;
}

function spamFilterWithSender(
  settings: SpamFilterSettings,
  address: string,
  action: "block" | "allow",
): SpamFilterSettings {
  const next = cloneSpamFilter(settings);
  const sender = address.trim().toLowerCase();
  if (!sender) return next;
  if (action === "block") {
    next.allowedSenders = next.allowedSenders.filter((rule) => !senderRuleMatches(sender, rule));
    if (!next.blockedSenders.some((rule) => rule.trim().toLowerCase() === sender)) {
      next.blockedSenders.push(sender);
    }
  } else {
    next.allowedSenders = next.allowedSenders.filter((rule) => !senderRuleMatches(sender, rule));
    next.allowedSenders.push(sender);
  }
  return next;
}

async function markAsSpam(thread: Thread): Promise<void> {
  const sender = senderForThread(thread);
  if (!sender || mailActionBusy.value) return;
  mailActionBusy.value = true;
  const previousFilter = cloneSpamFilter(state.spamFilter);
  const previousFolder = thread.folderId;
  try {
    const saved = await saveSpamFilter(spamFilterWithSender(previousFilter, sender, "block"), false);
    if (!saved) return;
    const moved = await relocateThread(thread, "junk");
    if (!moved) {
      await saveSpamFilter(previousFilter, false);
      return;
    }
    removeThreadFromList(thread.id);
    addToast(t("mail.toast.markedSpam", { sender }), "success", t("actions.undo"), async () => {
      await updateThread(thread.id, { folderId: previousFolder, syncToServer: true });
      await saveSpamFilter(previousFilter, false);
      await loadThreads();
    });
  } finally {
    mailActionBusy.value = false;
  }
}

async function markNotSpam(thread: Thread): Promise<void> {
  const sender = senderForThread(thread);
  if (!sender || mailActionBusy.value) return;
  mailActionBusy.value = true;
  const previousFilter = cloneSpamFilter(state.spamFilter);
  const previousFolder = thread.folderId;
  try {
    const saved = await saveSpamFilter(spamFilterWithSender(previousFilter, sender, "allow"), false);
    if (!saved) return;
    const moved = await relocateThread(thread, "inbox");
    if (!moved) {
      await saveSpamFilter(previousFilter, false);
      return;
    }
    removeThreadFromList(thread.id);
    addToast(t("mail.toast.notSpam", { sender }), "success", t("actions.undo"), async () => {
      await updateThread(thread.id, { folderId: previousFolder, syncToServer: true });
      await saveSpamFilter(previousFilter, false);
      await loadThreads();
    });
  } finally {
    mailActionBusy.value = false;
  }
}

async function blockSender(thread: Thread): Promise<void> {
  const sender = senderForThread(thread);
  if (!sender || mailActionBusy.value) return;
  const previousFilter = cloneSpamFilter(state.spamFilter);
  const nextFilter = spamFilterWithSender(previousFilter, sender, "block");
  const unchanged = JSON.stringify(nextFilter) === JSON.stringify(previousFilter);
  if (unchanged) {
    addToast(t("mail.toast.senderAlreadyBlocked", { sender }), "neutral");
    return;
  }
  mailActionBusy.value = true;
  try {
    const saved = await saveSpamFilter(nextFilter, false);
    if (!saved) return;
    addToast(t("mail.toast.senderBlocked", { sender }), "success", t("actions.undo"), async () => {
      await saveSpamFilter(previousFilter, false);
    });
  } finally {
    mailActionBusy.value = false;
  }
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
  const threads = sortedThreads.value;
  if (!threads.length) return;
  const index = threads.findIndex((thread) => thread.id === state.selectedThreadId);
  const nextIndex = Math.min(threads.length - 1, Math.max(0, index + direction));
  const target = threads[nextIndex];
  if (target && target.id !== state.selectedThreadId) void selectThread(target.id);
}

function updateWorkspaceWidth(): void {
  const width = workspaceElement.value?.clientWidth;
  if (width !== undefined && width > 0) workspaceWidth.value = width;
}

function updatePaneWidth(value: number, persist = false): void {
  const { min, max } = mailPaneBounds.value;
  setMailPaneWidth(Math.min(max, Math.max(min, value)), persist);
}

function startPaneResize(event: PointerEvent): void {
  if (event.button !== 0) return;
  const { min, max } = mailPaneBounds.value;
  panePointerId = event.pointerId;
  paneStartX = event.clientX;
  paneStartWidth = Math.min(max, Math.max(min, renderedMailPaneWidth.value));
  resizingPane.value = true;
  (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
}

function movePaneResize(event: PointerEvent): void {
  if (!resizingPane.value || event.pointerId !== panePointerId) return;
  const logicalDelta =
    viewportPixelsToLayout(event.clientX - paneStartX) * directionMultiplier.value;
  updatePaneWidth(paneStartWidth + logicalDelta);
}

function finishPaneResize(event: PointerEvent): void {
  if (!resizingPane.value || event.pointerId !== panePointerId) return;
  resizingPane.value = false;
  const target = event.currentTarget as HTMLElement;
  if (target.hasPointerCapture(event.pointerId)) {
    target.releasePointerCapture(event.pointerId);
  }
  panePointerId = null;
  setMailPaneWidth(renderedMailPaneWidth.value, true);
}

function handlePaneResizeKey(event: KeyboardEvent): void {
  const { min, max } = mailPaneBounds.value;
  const step = event.shiftKey ? 48 : 16;
  let next = renderedMailPaneWidth.value;
  if (event.key === "ArrowLeft") {
    next -= step * directionMultiplier.value;
  } else if (event.key === "ArrowRight") {
    next += step * directionMultiplier.value;
  } else if (event.key === "Home") {
    next = min;
  } else if (event.key === "End") {
    next = max;
  } else if (event.key === "Enter") {
    event.preventDefault();
    setMailPaneWidth(MAIL_PANE_WIDTH_DEFAULT, true);
    return;
  } else {
    return;
  }
  event.preventDefault();
  updatePaneWidth(next, true);
}

function resetPaneWidth(): void {
  setMailPaneWidth(MAIL_PANE_WIDTH_DEFAULT, true);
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
    const saved = await api.saveAttachment(attachment.id, attachment.filename);
    if (saved) addToast(t("mail.toast.downloaded", { name: attachment.filename }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    downloadingAttachmentId.value = "";
  }
}

function onReaderKey(event: KeyboardEvent): void {
  if (
    event.defaultPrevented ||
    event.repeat ||
    event.metaKey ||
    event.ctrlKey ||
    event.altKey ||
    event.shiftKey ||
    hasOpenDialog()
  ) {
    return;
  }
  const target = event.target instanceof Element ? event.target : null;
  if (
    target !== null &&
    (target.matches("input, textarea, select, [contenteditable=true]") ||
      target.closest("input, textarea, select, [contenteditable=true], [role='dialog'], [role='listbox']") !== null)
  ) {
    return;
  }
  const key = event.key.toLowerCase();
  if (key === "j") nextThread(1);
  if (key === "k") nextThread(-1);
  if (key === "e" && selected.value) {
    if (selectedRole.value === "trash") void restoreFromTrash(selected.value.thread);
    else if (selectedRole.value === "junk") void markNotSpam(selected.value.thread);
    else void moveThread(selected.value.thread, "archive", t("actions.archive"));
  }
  if (key === "s" && selected.value && !selectedRole.value.match(/^(trash|junk)$/)) {
    void toggleFlag();
  }
}

onMounted(() => {
  window.addEventListener("openmailx-focus-search", focusSearch);
  window.addEventListener("keydown", onReaderKey);
  window.addEventListener("resize", updateWorkspaceWidth);
  threadList.value?.addEventListener("touchstart", handlePullTouchStart, { passive: true });
  threadList.value?.addEventListener("touchmove", handlePullTouchMove, { passive: false });
  threadList.value?.addEventListener("touchend", handlePullTouchEnd, { passive: true });
  threadList.value?.addEventListener("touchcancel", handlePullTouchCancel, { passive: true });
  readerX.set(
    compactSearch.value && !state.selectedThreadId
      ? readerClosedX()
      : 0,
  );
  updateWorkspaceWidth();
  if (
    typeof ResizeObserver !== "undefined" &&
    workspaceElement.value !== undefined
  ) {
    workspaceResizeObserver = new ResizeObserver(updateWorkspaceWidth);
    workspaceResizeObserver.observe(workspaceElement.value);
  }
  compactSearchQuery ??= window.matchMedia(compactSearchMedia);
  compactSearch.value = compactSearchQuery.matches;
  mobileSearchExpanded.value = compactSearchQuery.matches
    ? Boolean(state.searchQuery.trim())
    : true;
  compactSearchQuery.addEventListener("change", handleCompactSearchChange);
});
onBeforeUnmount(() => {
  window.removeEventListener("openmailx-focus-search", focusSearch);
  window.removeEventListener("keydown", onReaderKey);
  window.removeEventListener("resize", updateWorkspaceWidth);
  threadList.value?.removeEventListener("touchstart", handlePullTouchStart);
  threadList.value?.removeEventListener("touchmove", handlePullTouchMove);
  threadList.value?.removeEventListener("touchend", handlePullTouchEnd);
  threadList.value?.removeEventListener("touchcancel", handlePullTouchCancel);
  cancelPullSyncIndicator();
  pullAnimation?.stop();
  readerAnimation?.stop();
  readerGesturePointerId = null;
  workspaceResizeObserver?.disconnect();
  compactSearchQuery?.removeEventListener("change", handleCompactSearchChange);
  window.clearTimeout(searchTimer);
  readerAnimation?.stop();
  panePointerId = null;
});

watch(sortOrder, (value) => {
  window.localStorage.setItem(MAIL_SORT_STORAGE_KEY, value);
});

watch(
  () => Boolean(state.selectedThreadId),
  (selected, wasSelected) => {
    readerGestureSequence += 1;
    readerAnimation?.stop();
    if (!compactSearch.value) {
      readerX.set(0);
      return;
    }
    const closed = readerClosedX();
    if (selected && !wasSelected) {
      readerX.set(closed);
      animateReaderX(0, 0);
      return;
    }
    if (!selected && wasSelected && Math.abs(readerX.get() - closed) > 1) {
      animateReaderX(closed, 0);
    }
  },
);

watch(compactSearch, (compact) => {
  readerGestureSequence += 1;
  readerAnimation?.stop();
  if (!compact) {
    readerX.set(0);
    return;
  }
  readerX.set(state.selectedThreadId ? 0 : readerClosedX());
});

watch(directionMultiplier, () => {
  if (!compactSearch.value) {
    readerX.set(0);
    return;
  }
  readerX.set(state.selectedThreadId ? 0 : readerClosedX());
});

watch(workspaceWidth, () => {
  if (compactSearch.value && !state.selectedThreadId) {
    readerX.set(readerClosedX());
  }
});
</script>

<template>
  <div
    ref="workspaceElement"
    class="mail-workspace"
    :class="{
      'has-detail': state.selectedThreadId,
      'is-resizing-pane': resizingPane,
    }"
  >
    <section class="thread-pane" :aria-label="t('mail.listLabel')">
      <header class="pane-toolbar">
        <div class="pane-toolbar__title">
          <template v-if="inboxScope">
            <h1 class="sr-only">{{ title }}</h1>
            <UiSelect
              class="mail-title-select"
              :model-value="state.mailScope.accountId"
              :options="accountSwitchOptions"
              :trigger-label="title"
              :aria-label="t('mail.accountSwitcher.label')"
              @change="switchInboxAccount"
            />
          </template>
          <h1 v-else>{{ title }}</h1>
        </div>
        <div class="pane-toolbar__actions">
          <button
            v-if="isTrashScope"
            class="icon-button icon-button--labeled icon-button--danger"
            type="button"
            :disabled="permanentBusy"
            :aria-label="t('mail.actions.emptyTrash')"
            :title="t('mail.actions.emptyTrash')"
            @click="openEmptyTrashConfirm"
          >
            <Trash2 :size="17" /><span>{{ t("mail.actions.emptyTrash") }}</span>
          </button>
          <button
            v-else-if="isJunkScope"
            class="icon-button icon-button--labeled"
            type="button"
            :aria-label="t('mail.actions.filterSettings')"
            :title="t('mail.actions.filterSettings')"
            @click="emit('settings')"
          >
            <SlidersHorizontal :size="17" /><span>{{ t("mail.actions.filterSettings") }}</span>
          </button>
          <button
            v-if="supportsMarkAllRead"
            class="icon-button"
            type="button"
            :disabled="markingAllRead || !state.threads.length"
            :aria-label="markingAllRead ? t('mail.actions.markingAllRead') : t('mail.actions.markAllRead')"
            :title="markingAllRead ? t('mail.actions.markingAllRead') : t('mail.actions.markAllRead')"
            @click="markAllRead"
          >
            <LoaderCircle v-if="markingAllRead" class="spinning" :size="17" />
            <CheckCheck v-else :size="17" />
          </button>
          <div class="mail-view-filters">
            <button
              class="icon-button"
              :class="{ 'is-active': state.mailScope.view === 'unread' }"
              type="button"
              :aria-label="t('mail.filters.unread')"
              :aria-pressed="state.mailScope.view === 'unread'"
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
              :aria-pressed="state.mailScope.view === 'flagged'"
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
              :aria-pressed="state.mailScope.view === 'attachments'"
              :title="t('mail.filters.attachments')"
              @click="viewFilter('attachments')"
            >
              <Paperclip :size="17" />
            </button>
            <button
              class="icon-button mail-search-toggle"
              :class="{ 'is-active': mobileSearchExpanded || Boolean(state.searchQuery.trim()) }"
              type="button"
              aria-controls="mail-search-panel"
              :aria-expanded="mailSearchVisible"
              :aria-label="t('mail.searchLabel')"
              :title="t('mail.searchLabel')"
              @click="toggleMobileSearch"
            >
              <Search :size="17" />
            </button>
          </div>
        </div>
      </header>

      <m.div
        id="mail-search-panel"
        class="search-shell-slot"
        :class="{ 'is-collapsed': !mailSearchVisible }"
        :transformPagePoint="motionPointFromViewport"
        :initial="false"
        :animate="mailSearchSlotMotion"
        :transition="mailSearchTransition"
        :inert="mailSearchVisible ? undefined : true"
        :aria-hidden="mailSearchVisible ? undefined : 'true'"
      >
        <div class="search-shell" @focusout="handleSearchFocusOut">
          <Search :size="17" />
          <input
            ref="searchInput"
            v-model="state.searchQuery"
            type="search"
            :placeholder="t('mail.searchPlaceholder')"
            :aria-label="t('mail.searchLabel')"
            autocomplete="off"
            @keydown="handleSearchKeydown"
          />
          <button v-if="state.searchQuery" class="search-clear" type="button" :aria-label="t('mail.clearSearch')" @click="clearSearch">
            <X :size="14" />
          </button>
          <kbd v-else>{{ searchShortcut }}</kbd>
        </div>
      </m.div>

      <div class="list-context-row">
        <span>{{ state.threadsLoading ? t("mail.refreshing") : t("mail.threadCount", { count: listCount }) }}</span>
        <div class="list-context-row__actions">
          <button
            v-if="state.mailScope.view"
            type="button"
            @click="state.mailScope.view = ''; loadThreads()"
          >
            {{ t("mail.clearFilters") }}
          </button>
          <UiSelect
            v-model="sortOrder"
            class="mail-sort-select"
            :options="sortOptions"
            :aria-label="t('mail.sortLabel')"
          />
        </div>
      </div>

      <div
        ref="threadList"
        class="thread-list"
        aria-live="polite"
        :aria-busy="state.threadsLoading"
        @scroll.passive="closeActiveSwipeReveal"
      >
        <m.div
          v-if="inboxScope && compactSearch"
          class="pull-sync-indicator"
          :class="[`is-${pullSyncPhase}`, { 'is-active': pullSyncPhase === 'pulling' || pullSyncPhase === 'ready' }]"
          :style="{ height: pullHeight }"
          role="status"
          aria-live="polite"
          aria-atomic="true"
        >
          <m.span
            class="pull-sync-indicator__content"
            :style="{ opacity: pullContentOpacity, scale: pullContentScale }"
          >
            <LoaderCircle v-if="pullSyncPhase === 'syncing'" class="spinning" :size="17" />
            <Check v-else-if="pullSyncPhase === 'complete'" :size="17" />
            <CircleAlert v-else-if="pullSyncPhase === 'error'" :size="17" />
            <ArrowDown v-else :size="17" />
            <span>{{ pullSyncLabel }}</span>
          </m.span>
        </m.div>
        <template v-if="state.threadsLoading && !state.threads.length">
          <div v-for="index in 6" :key="index" class="thread-skeleton">
            <span></span><div><i></i><i></i><i></i></div>
          </div>
        </template>
        <div v-else-if="!state.threads.length" class="list-empty">
          <span class="list-empty__mark"><component :is="emptyState.icon" :size="24" /></span>
          <h2>{{ t(emptyState.title) }}</h2>
          <p>{{ t(emptyState.body) }}</p>
        </div>
        <SwipeThreadRow
          v-for="thread in sortedThreads"
          :key="thread.id"
          :thread="thread"
          :selected="thread.id === state.selectedThreadId"
          :account-color="accountById.get(thread.accountId)?.accent ?? '#2563d9'"
          :folder-role="scopeRole"
          @select="selectThread(thread.id)"
          @archive="moveThread(thread, 'archive', t('actions.archive'))"
          @flag="toggleFlag(thread)"
          @restore="restoreFromTrash(thread)"
          @delete-forever="requestPermanentDelete(thread)"
          @not-spam="markNotSpam(thread)"
          @trash="moveThread(thread, 'trash', t('actions.delete'))"
        />
        <button v-if="state.nextCursor" class="load-more" type="button" @click="loadThreads(true)">{{ t("mail.loadOlder") }}</button>
      </div>
    </section>

    <div
      class="mail-pane-resizer"
      role="separator"
      aria-orientation="vertical"
      tabindex="0"
      :aria-label="t('mail.layout.resizeLabel')"
      :aria-valuemin="mailPaneBounds.min"
      :aria-valuemax="mailPaneBounds.max"
      :aria-valuenow="renderedMailPaneWidth"
      :aria-valuetext="`${renderedMailPaneWidth}px`"
      :title="t('mail.layout.resizeHint')"
      @pointerdown="startPaneResize"
      @pointermove="movePaneResize"
      @pointerup="finishPaneResize"
      @pointercancel="finishPaneResize"
      @dblclick="resetPaneWidth"
      @keydown="handlePaneResizeKey"
    ></div>

    <m.section
      class="reader-pane"
      :style="{ x: readerX }"
      :aria-label="t('mail.readerLabel')"
      @pointerdown="startReaderGesture"
      @pointermove="moveReaderGesture"
      @pointerup="finishReaderGesture($event, false)"
      @pointercancel="finishReaderGesture($event, true)"
      @click.capture="blockReaderSwipeClick"
    >
      <button class="mobile-reader-back" type="button" @click="closeReader">
        <ArrowLeft class="directional-icon" :size="18" /> {{ t("mail.backToList") }}
      </button>

      <template v-if="state.selectedThread">
        <header class="reader-toolbar">
          <div class="reader-toolbar__group">
            <template v-if="selectedRole === 'trash'">
              <button
                class="icon-button icon-button--labeled"
                type="button"
                :disabled="mailActionBusy"
                :aria-label="t('mail.actions.restore')"
                :title="t('mail.actions.restore')"
                @click="restoreFromTrash(state.selectedThread.thread)"
              >
                <LoaderCircle v-if="mailActionBusy" class="spinning" :size="17" />
                <RotateCcw v-else :size="17" /><span>{{ t("mail.actions.restore") }}</span>
              </button>
              <button
                class="icon-button icon-button--labeled icon-button--danger"
                type="button"
                :disabled="permanentBusy"
                :aria-label="t('mail.actions.deleteForever')"
                :title="t('mail.actions.deleteForever')"
                @click="requestPermanentDelete(state.selectedThread.thread)"
              >
                <Trash2 :size="17" /><span>{{ t("mail.actions.deleteForever") }}</span>
              </button>
            </template>
            <template v-else-if="selectedRole === 'junk'">
              <button
                class="icon-button icon-button--labeled"
                type="button"
                :disabled="mailActionBusy"
                :aria-label="t('mail.actions.notSpam')"
                :title="t('mail.actions.notSpam')"
                @click="markNotSpam(state.selectedThread.thread)"
              >
                <LoaderCircle v-if="mailActionBusy" class="spinning" :size="17" />
                <Inbox v-else :size="17" /><span>{{ t("mail.actions.notSpam") }}</span>
              </button>
              <button
                class="icon-button icon-button--labeled"
                type="button"
                :disabled="mailActionBusy"
                :aria-label="t('mail.actions.blockSender')"
                :title="t('mail.actions.blockSenderHint')"
                @click="blockSender(state.selectedThread.thread)"
              >
                <ShieldBan :size="17" /><span>{{ t("mail.actions.blockSender") }}</span>
              </button>
              <button
                class="icon-button icon-button--labeled"
                type="button"
                :disabled="deletingThread"
                :aria-label="t('actions.delete')"
                :title="t('actions.delete')"
                @click="requestDelete(state.selectedThread.thread)"
              >
                <Trash2 :size="17" /><span>{{ t("actions.delete") }}</span>
              </button>
            </template>
            <template v-else>
              <button
                class="icon-button icon-button--labeled"
                type="button"
                :aria-label="t('actions.archive')"
                :title="t('actions.archive')"
                @click="moveThread(state.selectedThread.thread, 'archive', t('actions.archive'))"
              >
                <Archive :size="17" /><span>{{ t("actions.archive") }}</span>
              </button>
              <button
                class="icon-button icon-button--labeled"
                type="button"
                :disabled="mailActionBusy"
                :aria-label="t('mail.actions.markSpam')"
                :title="t('mail.actions.markSpamHint')"
                @click="markAsSpam(state.selectedThread.thread)"
              >
                <LoaderCircle v-if="mailActionBusy" class="spinning" :size="17" />
                <ShieldBan v-else :size="17" /><span>{{ t("mail.actions.markSpam") }}</span>
              </button>
              <button
                class="icon-button icon-button--labeled"
                type="button"
                :disabled="deletingThread"
                :aria-label="t('actions.delete')"
                :title="t('actions.delete')"
                @click="requestDelete(state.selectedThread.thread)"
              >
                <Trash2 :size="17" /><span>{{ t("actions.delete") }}</span>
              </button>
              <button
                class="icon-button icon-button--labeled"
                :class="{ 'is-active': state.selectedThread.thread.isFlagged }"
                type="button"
                :aria-label="t('actions.flag')"
                :title="t('actions.flag')"
                @click="toggleFlag(state.selectedThread.thread)"
              >
                <Star :size="17" :fill="state.selectedThread.thread.isFlagged ? 'currentColor' : 'none'" /><span>{{ t("actions.flag") }}</span>
              </button>
            </template>
            <button
              v-if="translationReady"
              class="icon-button icon-button--labeled"
              :class="{ 'is-active': readerTranslationBusy || Boolean(readerTranslation) }"
              type="button"
              :disabled="readerTranslationBusy"
              :aria-label="readerTranslationBusy ? t('mail.translation.translating') : t('mail.translation.translate')"
              :title="`${t('mail.translation.translate')} · ${resultLanguageLabel}`"
              @click="translateThread"
            >
              <LoaderCircle v-if="readerTranslationBusy" class="spinning" :size="16" />
              <Languages v-else :size="17" />
              <span>{{ t("mail.translation.short") }}</span>
            </button>
            <button
              v-if="showContentPolicyBar"
              class="icon-button icon-button--labeled"
              :class="{ 'is-active': contentPolicyOverridden }"
              type="button"
              :aria-label="contentPolicyOverridden ? t('mail.contentPolicy.restore') : t('mail.contentPolicy.load')"
              :title="contentPolicyTooltip"
              @click="contentPolicyOverridden ? restoreContentPolicy() : allowRemoteContentForThread()"
            >
              <Globe2 v-if="contentPolicyOverridden" :size="17" />
              <ShieldCheck v-else-if="state.mailContentPolicy === 'limit_trackers'" :size="17" />
              <ShieldBan v-else :size="17" />
              <span>{{ contentPolicyOverridden ? t("mail.contentPolicy.restore") : t("mail.contentPolicy.load") }}</span>
            </button>
          </div>
          <div class="reader-toolbar__group">
            <button class="icon-button" type="button" :aria-label="t('mail.previous')" @click="nextThread(-1)"><ArrowLeft class="directional-icon" :size="17" /></button>
            <button class="icon-button" type="button" :aria-label="t('mail.next')" @click="nextThread(1)"><ArrowRight class="directional-icon" :size="17" /></button>
            <div class="reader-more-control">
              <MoreHorizontal :size="18" aria-hidden="true" />
              <UiSelect
                class="reader-more-select"
                :model-value="''"
                :options="readerMoreOptions"
                :trigger-label="t('actions.more')"
                :aria-label="t('actions.more')"
                @change="handleReaderMoreAction"
              />
            </div>
          </div>
        </header>

        <div ref="reader" class="reader-scroll">
          <div class="reader-heading">
            <div class="reader-subject-row">
              <h2>{{ state.selectedThread.thread.subject }}</h2>
            </div>
          </div>

          <section
            v-if="readerTranslation || readerTranslationBusy || readerTranslationError"
            class="reader-ai reader-translation"
            aria-live="polite"
          >
            <div
              v-if="readerTranslation || readerTranslationBusy"
              class="reader-ai__result"
              role="region"
              :aria-label="t('mail.translation.resultTitle')"
            >
              <header>
                <span>
                  <Languages :size="13" />
                  {{ t("mail.translation.resultTitle") }}
                </span>
                <div v-if="readerTranslation">
                  <button
                    type="button"
                    :aria-label="t('actions.copy')"
                    :title="t('actions.copy')"
                    @click="copyReaderTranslation"
                  >
                    <Copy :size="14" />
                  </button>
                  <button
                    type="button"
                    :aria-label="t('actions.close')"
                    :title="t('actions.close')"
                    @click="closeReaderTranslation"
                  >
                    <X :size="14" />
                  </button>
                </div>
              </header>
              <div
                v-if="readerTranslationBusy"
                class="reader-ai__loading"
                aria-hidden="true"
              >
                <i></i><i></i><i></i>
              </div>
              <p v-else>{{ readerTranslation }}</p>
            </div>
            <p v-if="readerTranslationError" class="reader-ai__error" role="alert">
              <CircleAlert :size="14" />
              {{ readerTranslationError }}
            </p>
          </section>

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
                <time :datetime="message.receivedAt">{{ fullDate(message.receivedAt) }}</time>
              </header>
              <div class="message-body" :class="{ 'message-body--rich': message.bodyHtml }">
                <div
                  v-if="message.bodyHtml"
                  class="message-rich"
                  v-html="preparedContent(message).html"
                  @click="handleRichMailLinkClick"
                ></div>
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
    </m.section>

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

        <div class="delete-choice-grid motion-choice" role="radiogroup" :aria-label="t('mail.delete.scope')">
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
            <MotionTabSlider
              :active="deleteChoice === 'local'"
              layout-id="mail-delete-scope-slider"
              border-radius="var(--radius-md)"
              variant="soft"
            />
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
            <MotionTabSlider
              :active="deleteChoice === 'server'"
              layout-id="mail-delete-scope-slider"
              border-radius="var(--radius-md)"
              variant="soft"
            />
          </button>
        </div>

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

    <ModalShell
      v-if="permanentDeleteTarget || emptyTrashOpen"
      :title="permanentDialogTitle"
      :eyebrow="t('mail.delete.eyebrow')"
      size="small"
      @close="closePermanentDialog"
    >
      <div class="delete-dialog">
        <div class="delete-dialog__intro">
          <span class="delete-dialog__icon delete-dialog__icon--danger"><Trash2 :size="20" /></span>
          <div>
            <strong>{{ permanentDialogSubject }}</strong>
            <p>{{ permanentDialogBody }}</p>
          </div>
        </div>
        <p class="permanent-delete-note"><Server :size="15" /> {{ t("mail.permanent.serverNote") }}</p>
      </div>

      <template #footer>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" :disabled="permanentBusy" @click="closePermanentDialog">
            {{ t("actions.cancel") }}
          </button>
          <button class="button button--danger-solid" type="button" :disabled="permanentBusy" @click="confirmPermanentAction">
            <LoaderCircle v-if="permanentBusy" class="spinning" :size="16" />
            <Trash2 v-else :size="16" />
            {{ permanentBusy ? t("mail.permanent.deleting") : t("mail.actions.deleteForever") }}
          </button>
        </div>
      </template>
    </ModalShell>
  </div>
</template>
