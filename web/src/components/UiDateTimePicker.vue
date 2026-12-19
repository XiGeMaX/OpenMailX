<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  ref,
  watch,
} from "vue";
import { useI18n } from "vue-i18n";
import {
  CalendarDays,
  Check,
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
  Clock3,
  X,
} from "lucide-vue-next";
import {
  focusAdjacentTo,
  positionAnchoredPanel,
} from "../useAnchoredPanel";

type PickerMode = "date" | "time" | "datetime-local";

const props = withDefaults(
  defineProps<{
    modelValue: string;
    mode: PickerMode;
    min?: string;
    max?: string;
    disabled?: boolean;
    clearable?: boolean;
    ariaLabel?: string;
    labelledby?: string;
    placeholder?: string;
  }>(),
  {
    min: "",
    max: "",
    disabled: false,
    clearable: false,
    ariaLabel: "",
    labelledby: "",
    placeholder: "",
  },
);
const emit = defineEmits<{
  "update:modelValue": [value: string];
  change: [value: string];
}>();
const { t, locale } = useI18n();
const trigger = ref<HTMLButtonElement>();
const panel = ref<HTMLElement>();
const open = ref(false);
const panelStyle = ref<Record<string, string>>({});
const draftDate = ref("");
const draftTime = ref("09:00");
const viewYear = ref(new Date().getFullYear());
const viewMonth = ref(new Date().getMonth());
const focusedDate = ref("");
const panelId = `ui-datetime-${Math.random().toString(36).slice(2, 9)}`;
let viewportListening = false;

const today = new Date();
const todayKey = isoDay(today);

function isoDay(date: Date): string {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`;
}

function parseDay(value: string): Date | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(value);
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]) - 1;
  const day = Number(match[3]);
  const date = new Date(year, month, day);
  return date.getFullYear() === year &&
    date.getMonth() === month &&
    date.getDate() === day
    ? date
    : null;
}

function parseTime(value: string): string {
  const match = /(?:T|\s|^)(\d{2}):(\d{2})(?::\d{2})?/.exec(value);
  if (!match) return "";
  const hour = Number(match[1]);
  const minute = Number(match[2]);
  if (hour > 23 || minute > 59) return "";
  return `${match[1]}:${match[2]}`;
}

function modelTime(): string {
  if (props.mode === "date") return "";
  return parseTime(props.modelValue);
}

function safeModelDay(): string {
  const parsed = parseDay(props.modelValue);
  return parsed ? isoDay(parsed) : "";
}

function boundDay(value: string): string {
  if (!value || props.mode === "time") return "";
  const parsed = parseDay(value);
  return parsed ? isoDay(parsed) : "";
}

function timeMinutes(value: string): number | null {
  const normalized = parseTime(value);
  if (!normalized) return null;
  const [hour, minute] = normalized.split(":").map(Number);
  return hour * 60 + minute;
}

function dateTimeMinutes(day: string, time: string): number | null {
  const date = parseDay(day);
  const minutes = timeMinutes(time);
  if (!date || minutes === null) return null;
  return new Date(
    date.getFullYear(),
    date.getMonth(),
    date.getDate(),
    Math.floor(minutes / 60),
    minutes % 60,
  ).getTime();
}

function boundMinutes(value: string): number | null {
  if (!value) return null;
  if (props.mode === "time") return timeMinutes(value);
  const day = boundDay(value);
  const time = parseTime(value) || "00:00";
  return day ? dateTimeMinutes(day, time) : null;
}

const minDay = computed(() => boundDay(props.min));
const maxDay = computed(() => boundDay(props.max));

function dateDisabled(day: string): boolean {
  if (!day) return true;
  return Boolean(
    (minDay.value && day < minDay.value) ||
      (maxDay.value && day > maxDay.value),
  );
}

function timeDisabled(time: string): boolean {
  if (!/^\d{2}:\d{2}$/.test(time)) return true;
  if (props.mode === "time") {
    const current = timeMinutes(time);
    const minimum = timeMinutes(props.min);
    const maximum = timeMinutes(props.max);
    if (current === null) return true;
    return Boolean(
      (minimum !== null && current < minimum) ||
        (maximum !== null && current > maximum),
    );
  }
  if (props.mode === "datetime-local") {
    const current = dateTimeMinutes(draftDate.value, time);
    const minimum = boundMinutes(props.min);
    const maximum = boundMinutes(props.max);
    if (current === null) return true;
    return Boolean(
      (minimum !== null && current < minimum) ||
        (maximum !== null && current > maximum),
    );
  }
  return false;
}

function roundedCurrentTime(): string {
  const now = new Date();
  const rounded = new Date(
    now.getFullYear(),
    now.getMonth(),
    now.getDate(),
    now.getHours(),
    Math.ceil(now.getMinutes() / 15) * 15,
  );
  return `${String(rounded.getHours()).padStart(2, "0")}:${String(rounded.getMinutes()).padStart(2, "0")}`;
}

function defaultTimeFor(day: string): string {
  if (props.mode === "time" && props.min) {
    const minimum = parseTime(props.min);
    if (minimum && !timeDisabled(minimum)) return minimum;
  }
  if (props.mode === "datetime-local" && props.min && day === minDay.value) {
    const minimum = parseTime(props.min);
    if (minimum) return minimum;
  }
  return roundedCurrentTime();
}

function closestEnabledTime(preferred: string): string {
  if (!timeDisabled(preferred)) return preferred;
  const [hour, minute] = preferred.split(":").map(Number);
  const preferredTotal = hour * 60 + minute;
  let best = preferred;
  let bestDistance = Number.POSITIVE_INFINITY;
  for (let total = 0; total < 24 * 60; total += 1) {
    const candidate = `${String(Math.floor(total / 60)).padStart(2, "0")}:${String(total % 60).padStart(2, "0")}`;
    if (timeDisabled(candidate)) continue;
    const distance = Math.abs(total - preferredTotal);
    if (distance < bestDistance) {
      best = candidate;
      bestDistance = distance;
    }
  }
  return best;
}

function normalizeDraftTime(): void {
  draftTime.value = closestEnabledTime(draftTime.value || "09:00");
}

function displayValue(): string {
  if (!props.modelValue) {
    return (
      props.placeholder ||
      t(
        props.mode === "date"
          ? "controls.picker.datePlaceholder"
          : props.mode === "time"
            ? "controls.picker.timePlaceholder"
            : "controls.picker.dateTimePlaceholder",
      )
    );
  }
  const day = parseDay(props.modelValue);
  const time = parseTime(props.modelValue);
  if (props.mode === "time" && time) {
    const [hour, minute] = time.split(":").map(Number);
    const date = new Date(2000, 0, 1, hour, minute);
    return new Intl.DateTimeFormat(locale.value, {
      hour: "2-digit",
      minute: "2-digit",
    }).format(date);
  }
  if (!day) return props.modelValue;
  if (props.mode === "datetime-local" && time) {
    const [hour, minute] = time.split(":").map(Number);
    const date = new Date(
      day.getFullYear(),
      day.getMonth(),
      day.getDate(),
      hour,
      minute,
    );
    return new Intl.DateTimeFormat(locale.value, {
      dateStyle: "medium",
      timeStyle: "short",
    }).format(date);
  }
  return new Intl.DateTimeFormat(locale.value, {
    year: "numeric",
    month: "short",
    day: "numeric",
  }).format(day);
}

const displayLabel = computed(displayValue);
const monthLabel = computed(() =>
  new Intl.DateTimeFormat(locale.value, {
    year: "numeric",
    month: "long",
  }).format(new Date(viewYear.value, viewMonth.value, 1)),
);
const weekdays = computed(() => {
  const formatter = new Intl.DateTimeFormat(locale.value, { weekday: "short" });
  return Array.from({ length: 7 }, (_, index) =>
    formatter.format(new Date(2024, 0, 1 + index)),
  );
});
const monthDays = computed(() => {
  const first = new Date(viewYear.value, viewMonth.value, 1);
  const mondayOffset = (first.getDay() + 6) % 7;
  const start = new Date(
    viewYear.value,
    viewMonth.value,
    1 - mondayOffset,
  );
  return Array.from(
    { length: 42 },
    (_, index) =>
      new Date(start.getFullYear(), start.getMonth(), start.getDate() + index),
  );
});
const selectedHour = computed(() => Number(draftTime.value.slice(0, 2)));
const selectedMinute = computed(() => Number(draftTime.value.slice(3, 5)));
const hours = Array.from({ length: 24 }, (_, index) => index);
const minutes = Array.from({ length: 60 }, (_, index) => index);

function compact(value: number): string {
  return String(value).padStart(2, "0");
}

function formattedTime(hour: number, minute = selectedMinute.value): string {
  return `${compact(hour)}:${compact(minute)}`;
}

function hourDisabled(hour: number): boolean {
  return Array.from({ length: 60 }, (_, minute) =>
    timeDisabled(formattedTime(hour, minute)),
  ).every(Boolean);
}

function reposition(): void {
  panelStyle.value = positionAnchoredPanel(trigger.value, {
    minWidth: props.mode === "time" ? 260 : 336,
    maxWidth: props.mode === "time" ? 320 : 380,
    maxHeight: 560,
    preferredHeight:
      props.mode === "time" ? 280 : props.mode === "date" ? 340 : 540,
  }) as Record<string, string>;
}

function prepareDraft(): void {
  const selectedDay = safeModelDay();
  const selectedTime = modelTime();
  if (props.mode === "time") {
    draftDate.value = todayKey;
    draftTime.value = selectedTime || defaultTimeFor(todayKey);
  } else {
    if (selectedDay) {
      draftDate.value = selectedDay;
    } else if (!dateDisabled(todayKey)) {
      draftDate.value = todayKey;
    } else if (minDay.value) {
      draftDate.value = minDay.value;
    } else if (maxDay.value) {
      draftDate.value = maxDay.value;
    } else {
      draftDate.value = todayKey;
    }
    draftTime.value =
      selectedTime || defaultTimeFor(draftDate.value);
  }
  normalizeDraftTime();
  const view = parseDay(draftDate.value) ?? today;
  viewYear.value = view.getFullYear();
  viewMonth.value = view.getMonth();
  focusedDate.value = draftDate.value;
}

function currentResult(): string {
  if (props.mode === "date") return draftDate.value;
  if (props.mode === "time") return draftTime.value;
  if (!draftDate.value || !draftTime.value) return "";
  return `${draftDate.value}T${draftTime.value}`;
}

function commit(): void {
  const next = currentResult();
  if (next === props.modelValue) return;
  emit("update:modelValue", next);
  emit("change", next);
}

function openPanel(): void {
  if (props.disabled || open.value) return;
  open.value = true;
  prepareDraft();
  void nextTick(() => {
    reposition();
    if (props.mode === "time") focusHour(selectedHour.value);
    else focusDate(focusedDate.value);
  });
}

function closePanel(restoreFocus = true): void {
  if (!open.value) return;
  open.value = false;
  if (restoreFocus) {
    void nextTick(() => trigger.value?.focus({ preventScroll: true }));
  }
}

function focusDate(day: string): void {
  void nextTick(() => {
    panel.value
      ?.querySelector<HTMLElement>(`[data-calendar-date="${day}"]`)
      ?.focus({ preventScroll: true });
  });
}

function focusHour(hour: number): void {
  void nextTick(() => {
    const target = panel.value?.querySelector<HTMLElement>(
      `[data-hour="${hour}"]`,
    );
    target?.scrollIntoView({ block: "center" });
    target?.focus({ preventScroll: true });
  });
}

function focusMinute(minute: number): void {
  void nextTick(() => {
    const target = panel.value?.querySelector<HTMLElement>(
      `[data-minute="${minute}"]`,
    );
    target?.scrollIntoView({ block: "center" });
    target?.focus({ preventScroll: true });
  });
}

function selectDay(date: Date): void {
  const day = isoDay(date);
  if (dateDisabled(day)) return;
  draftDate.value = day;
  focusedDate.value = day;
  viewYear.value = date.getFullYear();
  viewMonth.value = date.getMonth();
  normalizeDraftTime();
  if (props.mode === "date") {
    commit();
    closePanel();
  } else {
    commit();
  }
}

function selectHour(hour: number): void {
  if (hourDisabled(hour)) return;
  const candidate = formattedTime(hour);
  draftTime.value = closestEnabledTime(candidate);
  commit();
  focusHour(selectedHour.value);
}

function selectMinute(minute: number): void {
  const candidate = formattedTime(selectedHour.value, minute);
  if (timeDisabled(candidate)) return;
  draftTime.value = candidate;
  commit();
  focusMinute(minute);
}

function selectToday(): void {
  const todayDate = new Date();
  if (dateDisabled(todayKey)) return;
  selectDay(todayDate);
}

function clearValue(): void {
  emit("update:modelValue", "");
  emit("change", "");
  closePanel();
}

function moveFocusedDay(key: string): void {
  const current = parseDay(focusedDate.value) ?? new Date();
  const next = new Date(current);
  if (key === "ArrowLeft") next.setDate(next.getDate() - 1);
  else if (key === "ArrowRight") next.setDate(next.getDate() + 1);
  else if (key === "ArrowUp") next.setDate(next.getDate() - 7);
  else if (key === "ArrowDown") next.setDate(next.getDate() + 7);
  else if (key === "PageUp") next.setMonth(next.getMonth() - 1);
  else if (key === "PageDown") next.setMonth(next.getMonth() + 1);
  else return;
  const nextKey = isoDay(next);
  if (dateDisabled(nextKey)) return;
  focusedDate.value = nextKey;
  viewYear.value = next.getFullYear();
  viewMonth.value = next.getMonth();
  focusDate(nextKey);
}

function onDayKeydown(event: KeyboardEvent, date: Date): void {
  if (
    ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "PageUp", "PageDown"].includes(
      event.key,
    )
  ) {
    event.preventDefault();
    focusedDate.value = isoDay(date);
    moveFocusedDay(event.key);
  }
}

function onHourKeydown(event: KeyboardEvent, hour: number): void {
  if (
    ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End"].includes(
      event.key,
    )
  ) {
    event.preventDefault();
    let next = hour;
    if (event.key === "Home") next = 0;
    else if (event.key === "End") next = 23;
    else {
      const direction =
        event.key === "ArrowDown" || event.key === "ArrowRight" ? 1 : -1;
      next = Math.min(23, Math.max(0, hour + direction));
    }
    while (next >= 0 && next <= 23 && hourDisabled(next)) {
      next += event.key === "ArrowLeft" || event.key === "ArrowUp" ? -1 : 1;
    }
    if (next >= 0 && next <= 23) selectHour(next);
  }
}

function onMinuteKeydown(event: KeyboardEvent, minute: number): void {
  if (
    ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End"].includes(
      event.key,
    )
  ) {
    event.preventDefault();
    let next = minute;
    if (event.key === "Home") next = 0;
    else if (event.key === "End") next = 59;
    else {
      const direction =
        event.key === "ArrowDown" || event.key === "ArrowRight" ? 1 : -1;
      next = Math.min(59, Math.max(0, minute + direction));
    }
    while (
      next >= 0 &&
      next <= 59 &&
      timeDisabled(formattedTime(selectedHour.value, next))
    ) {
      next += event.key === "ArrowLeft" || event.key === "ArrowUp" ? -1 : 1;
    }
    if (next >= 0 && next <= 59) selectMinute(next);
  }
}

function changeMonth(delta: number): void {
  const next = new Date(viewYear.value, viewMonth.value + delta, 1);
  viewYear.value = next.getFullYear();
  viewMonth.value = next.getMonth();
}

function changeYear(delta: number): void {
  viewYear.value += delta;
}

function dayLabel(date: Date): string {
  return new Intl.DateTimeFormat(locale.value, { dateStyle: "full" }).format(date);
}

function onTriggerKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape" && open.value) {
    event.preventDefault();
    event.stopPropagation();
    closePanel();
    return;
  }
  if (event.key === "ArrowDown" && !open.value) {
    event.preventDefault();
    openPanel();
  }
}

function onPanelKeydown(event: KeyboardEvent): void {
  if (event.key === "Escape") {
    event.preventDefault();
    event.stopPropagation();
    closePanel();
  } else if (event.key === "Tab") {
    event.preventDefault();
    event.stopPropagation();
    const backwards = event.shiftKey;
    closePanel(false);
    focusAdjacentTo(trigger.value, backwards);
  }
}

function onDocumentPointerDown(event: PointerEvent): void {
  const target = event.target as Node | null;
  if (
    target &&
    !trigger.value?.contains(target) &&
    !panel.value?.contains(target)
  ) {
    closePanel(false);
  }
}

function onViewportChange(): void {
  if (open.value) reposition();
}

function removeViewportListeners(): void {
  if (!viewportListening) return;
  window.removeEventListener("resize", onViewportChange);
  window.removeEventListener("scroll", onViewportChange, true);
  window.visualViewport?.removeEventListener("resize", onViewportChange);
  window.visualViewport?.removeEventListener("scroll", onViewportChange);
  document.removeEventListener("pointerdown", onDocumentPointerDown);
  viewportListening = false;
}

watch(open, (isOpen) => {
  if (isOpen && !viewportListening) {
    window.addEventListener("resize", onViewportChange, { passive: true });
    window.addEventListener("scroll", onViewportChange, {
      capture: true,
      passive: true,
    });
    window.visualViewport?.addEventListener("resize", onViewportChange, { passive: true });
    window.visualViewport?.addEventListener("scroll", onViewportChange, { passive: true });
    document.addEventListener("pointerdown", onDocumentPointerDown);
    viewportListening = true;
  } else if (!isOpen) {
    removeViewportListeners();
  }
});

onBeforeUnmount(removeViewportListeners);
</script>

<template>
  <div
    class="ui-picker"
    :class="[`ui-picker--${props.mode}`, { 'is-open': open, 'is-disabled': props.disabled }]"
  >
    <button
      ref="trigger"
      class="ui-picker__trigger"
      type="button"
      aria-haspopup="dialog"
      :aria-expanded="open"
      :aria-controls="panelId"
      :aria-label="props.ariaLabel || undefined"
      :aria-labelledby="props.labelledby || undefined"
      :disabled="props.disabled"
      @click="open ? closePanel() : openPanel()"
      @keydown="onTriggerKeydown"
    >
      <CalendarDays
        v-if="props.mode !== 'time'"
        class="ui-picker__leading"
        :size="15"
        aria-hidden="true"
      />
      <Clock3 v-else class="ui-picker__leading" :size="15" aria-hidden="true" />
      <span class="ui-picker__value" :class="{ 'is-placeholder': !props.modelValue }">
        <bdi>{{ displayLabel }}</bdi>
      </span>
      <ChevronDown class="ui-picker__chevron" :size="15" aria-hidden="true" />
    </button>

    <Teleport to="body">
      <Transition name="ui-popover">
        <div
          v-if="open"
          :id="panelId"
          ref="panel"
          class="ui-popover-layer ui-picker__panel"
          :class="`ui-picker__panel--${props.mode}`"
          :style="panelStyle"
          role="dialog"
          :aria-label="props.ariaLabel || displayLabel"
          @keydown="onPanelKeydown"
        >
          <div v-if="props.mode !== 'time'" class="ui-calendar">
            <header class="ui-calendar__header">
              <button
                type="button"
                :aria-label="t('controls.picker.previousYear')"
                @click="changeYear(-1)"
              >
                <ChevronsLeft class="directional-icon" :size="17" />
              </button>
              <button
                type="button"
                :aria-label="t('controls.picker.previousMonth')"
                @click="changeMonth(-1)"
              >
                <ChevronLeft class="directional-icon" :size="17" />
              </button>
              <strong aria-live="polite">{{ monthLabel }}</strong>
              <button
                type="button"
                :aria-label="t('controls.picker.nextMonth')"
                @click="changeMonth(1)"
              >
                <ChevronRight class="directional-icon" :size="17" />
              </button>
              <button
                type="button"
                :aria-label="t('controls.picker.nextYear')"
                @click="changeYear(1)"
              >
                <ChevronsRight class="directional-icon" :size="17" />
              </button>
            </header>

            <div class="ui-calendar__weekdays" aria-hidden="true">
              <span v-for="weekday in weekdays" :key="weekday">{{ weekday }}</span>
            </div>
            <div class="ui-calendar__grid" role="grid" :aria-label="monthLabel">
              <button
                v-for="day in monthDays"
                :key="isoDay(day)"
                class="ui-calendar__day"
                :class="{
                  'is-outside': day.getMonth() !== viewMonth,
                  'is-today': isoDay(day) === todayKey,
                  'is-selected': isoDay(day) === draftDate,
                }"
                type="button"
                role="gridcell"
                :data-calendar-date="isoDay(day)"
                :aria-label="dayLabel(day)"
                :aria-selected="isoDay(day) === draftDate"
                :aria-current="isoDay(day) === todayKey ? 'date' : undefined"
                :disabled="dateDisabled(isoDay(day))"
                :tabindex="isoDay(day) === focusedDate ? 0 : -1"
                @click="selectDay(day)"
                @keydown="onDayKeydown($event, day)"
              >
                {{ day.getDate() }}
              </button>
            </div>
          </div>

          <div v-if="props.mode !== 'date'" class="ui-time">
            <div class="ui-time__heading">
              <Clock3 :size="14" />
              <span>{{ t("controls.picker.timeLabel") }}</span>
            </div>
            <div class="ui-time__columns">
              <div>
                <span class="ui-time__label">{{ t("controls.picker.hour") }}</span>
                <div
                  class="ui-time__list"
                  role="listbox"
                  :aria-label="t('controls.picker.hour')"
                >
                  <button
                    v-for="hour in hours"
                    :key="hour"
                    type="button"
                    role="option"
                    :aria-selected="hour === selectedHour"
                    :data-hour="hour"
                    :tabindex="hour === selectedHour ? 0 : -1"
                    :disabled="hourDisabled(hour)"
                    :class="{ 'is-selected': hour === selectedHour }"
                    @click="selectHour(hour)"
                    @keydown="onHourKeydown($event, hour)"
                  >
                    {{ compact(hour) }}
                  </button>
                </div>
              </div>
              <div>
                <span class="ui-time__label">{{ t("controls.picker.minute") }}</span>
                <div
                  class="ui-time__list"
                  role="listbox"
                  :aria-label="t('controls.picker.minute')"
                >
                  <button
                    v-for="minute in minutes"
                    :key="minute"
                    type="button"
                    role="option"
                    :aria-selected="minute === selectedMinute"
                    :data-minute="minute"
                    :tabindex="minute === selectedMinute ? 0 : -1"
                    :disabled="timeDisabled(formattedTime(selectedHour, minute))"
                    :class="{ 'is-selected': minute === selectedMinute }"
                    @click="selectMinute(minute)"
                    @keydown="onMinuteKeydown($event, minute)"
                  >
                    {{ compact(minute) }}
                  </button>
                </div>
              </div>
              <div class="ui-time__summary" aria-live="polite">
                <strong>{{ draftTime }}</strong>
                <Check :size="14" aria-hidden="true" />
              </div>
            </div>
          </div>

          <footer class="ui-picker__footer">
            <button
              v-if="props.mode !== 'time'"
              class="button button--ghost button--compact"
              type="button"
              :disabled="dateDisabled(todayKey)"
              @click="selectToday"
            >
              {{ t("calendar.today") }}
            </button>
            <span v-if="props.clearable" class="ui-picker__footer-spacer"></span>
            <button
              v-if="props.clearable"
              class="button button--ghost button--compact"
              type="button"
              @click="clearValue"
            >
              <X :size="14" />
              {{ t("controls.picker.clear") }}
            </button>
            <button
              v-if="props.mode !== 'date'"
              class="button button--primary button--compact"
              type="button"
              @click="commit(); closePanel()"
            >
              {{ t("controls.picker.done") }}
            </button>
          </footer>
        </div>
      </Transition>
    </Teleport>
  </div>
</template>
