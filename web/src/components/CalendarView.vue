<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArrowRight,
  CalendarPlus,
  ChevronLeft,
  ChevronRight,
  CircleAlert,
  Clock3,
  LoaderCircle,
  MapPin,
  Plus,
  Power,
  RefreshCw,
  Rss,
  Trash2,
  X,
} from "lucide-vue-next";
import { m } from "motion-v";
import { motionPointFromViewport } from "../motion";
import ModalShell from "./ModalShell.vue";
import MotionTabSlider from "./MotionTabSlider.vue";
import UiDateTimePicker from "./UiDateTimePicker.vue";
import UiSelect from "./UiSelect.vue";
import { api, ApiError } from "../api";
import { addToast, errorMessage, state } from "../workspace";
import { isoDate, shortTime } from "../format";
import type { CalendarEvent, CalendarSubscription } from "../types";

const { t, locale } = useI18n();
type CalendarMode = "month" | "week" | "agenda";
const props = defineProps<{ initialMode?: CalendarMode }>();
const mode = ref<CalendarMode>(props.initialMode ?? "month");
const today = new Date();
const currentDate = ref(new Date(today.getFullYear(), today.getMonth(), today.getDate()));
const selectedDate = ref(new Date(today.getFullYear(), today.getMonth(), today.getDate()));
const selectedEvent = ref<CalendarEvent | null>(null);
const editingEventId = ref("");
const editorOpen = ref(false);
const saving = ref(false);
const formError = ref("");
const subscriptionOpen = ref(false);
const subscriptionName = ref("");
const subscriptionURL = ref("");
const subscriptionCalendarId = ref(state.calendars[0]?.id ?? "");
const subscriptionSaving = ref(false);
const subscriptionError = ref("");
const syncingSubscriptionId = ref("");
const updatingSubscriptionId = ref("");
const deletingSubscriptionId = ref("");
const confirmDeleteSubscriptionId = ref("");
const hiddenSources = ref<string[]>([]);
const weekdays = computed(() => [
  t("calendar.weekdays.monday"),
  t("calendar.weekdays.tuesday"),
  t("calendar.weekdays.wednesday"),
  t("calendar.weekdays.thursday"),
  t("calendar.weekdays.friday"),
  t("calendar.weekdays.saturday"),
  t("calendar.weekdays.sunday"),
]);
const hours = Array.from({ length: 12 }, (_, index) => index + 8);
const form = reactive({
  calendarId: state.calendars[0]?.id ?? "",
  title: "",
  location: "",
  date: isoDate(today),
  start: "09:00",
  end: "10:00",
  attendees: "",
  notes: "",
});
const calendarOptions = computed(() =>
  state.calendars.map((calendar) => ({
    value: calendar.id,
    label: calendar.name,
  })),
);
const calendarColor = computed(() => new Map(state.calendars.map((calendar) => [calendar.id, calendar.color])));
const subscriptionMap = computed(() => new Map(state.calendarSubscriptions.map((subscription) => [subscription.id, subscription])));
const calendarSources = computed(() => [
  ...state.calendars.map((calendar) => ({
    key: `calendar:${calendar.id}`,
    name: calendar.name,
    color: calendar.color,
  })),
  ...state.calendarSubscriptions
    .filter((subscription) => subscription.enabled)
    .map((subscription) => ({
      key: `subscription:${subscription.id}`,
      name: subscription.name,
      color: subscription.color,
    })),
]);
const visibleEvents = computed(() =>
  state.events.filter(
    (event) =>
      !isSourceHidden(`calendar:${event.calendarId}`) &&
      (!event.subscriptionId || !isSourceHidden(`subscription:${event.subscriptionId}`)),
  ),
);

const heading = computed(() => {
  if (mode.value === "agenda") return t("calendar.upcoming");
  const formatter = new Intl.DateTimeFormat(locale.value, {
    year: "numeric",
    month: "long",
    ...(mode.value === "week" ? { day: "numeric" } : {}),
  });
  return formatter.format(currentDate.value);
});

const monthDays = computed(() => {
  const year = currentDate.value.getFullYear();
  const month = currentDate.value.getMonth();
  const first = new Date(year, month, 1);
  const mondayOffset = (first.getDay() + 6) % 7;
  const start = new Date(year, month, 1 - mondayOffset);
  return Array.from({ length: 42 }, (_, index) => new Date(start.getFullYear(), start.getMonth(), start.getDate() + index));
});

const weekDays = computed(() => {
  const mondayOffset = (currentDate.value.getDay() + 6) % 7;
  const start = new Date(currentDate.value.getFullYear(), currentDate.value.getMonth(), currentDate.value.getDate() - mondayOffset);
  return Array.from({ length: 7 }, (_, index) => new Date(start.getFullYear(), start.getMonth(), start.getDate() + index));
});

const upcoming = computed(() =>
  [...visibleEvents.value]
    .filter((event) => new Date(event.endsAt).getTime() >= Date.now() - 86_400_000)
    .sort((left, right) => +new Date(left.startsAt) - +new Date(right.startsAt))
    .slice(0, 6),
);

const selectedDayEvents = computed(() =>
  visibleEvents.value
    .filter((event) => isoDate(new Date(event.startsAt)) === isoDate(selectedDate.value))
    .sort((left, right) => +new Date(left.startsAt) - +new Date(right.startsAt)),
);

function isToday(date: Date): boolean {
  return date.toDateString() === today.toDateString();
}

function isCurrentMonth(date: Date): boolean {
  return date.getMonth() === currentDate.value.getMonth();
}

function isSourceHidden(key: string): boolean {
  return hiddenSources.value.includes(key);
}

function toggleSource(key: string): void {
  hiddenSources.value = isSourceHidden(key)
    ? hiddenSources.value.filter((item) => item !== key)
    : [...hiddenSources.value, key];
}

function sourceActionLabel(name: string, key: string): string {
  return t(isSourceHidden(key) ? "calendar.filters.show" : "calendar.filters.hide", { name });
}

function eventColor(event: CalendarEvent): string {
  if (event.subscriptionId) {
    const subscription = subscriptionMap.value.get(event.subscriptionId);
    if (subscription) return subscription.color;
  }
  return calendarColor.value.get(event.calendarId) ?? "#2563d9";
}

function eventsFor(date: Date): CalendarEvent[] {
  return visibleEvents.value
    .filter((event) => isoDate(new Date(event.startsAt)) === isoDate(date))
    .sort((left, right) => +new Date(left.startsAt) - +new Date(right.startsAt));
}

function eventStyle(event: CalendarEvent): Record<string, string> {
  const start = new Date(event.startsAt);
  const end = new Date(event.endsAt);
  const startMinutes = start.getHours() * 60 + start.getMinutes() - 8 * 60;
  const duration = Math.max(35, (end.getTime() - start.getTime()) / 60_000);
  return {
    top: `${Math.max(0, startMinutes * 0.75)}px`,
    height: `${Math.max(36, duration * 0.75)}px`,
    "--event-color": eventColor(event),
  };
}

function navigate(direction: -1 | 1): void {
  const next = new Date(currentDate.value);
  if (mode.value === "week") next.setDate(next.getDate() + 7 * direction);
  else next.setMonth(next.getMonth() + direction);
  currentDate.value = next;
}

function goToday(): void {
  currentDate.value = new Date(today.getFullYear(), today.getMonth(), today.getDate());
  selectedDate.value = new Date(today.getFullYear(), today.getMonth(), today.getDate());
}

function openEditor(date = selectedDate.value, event: CalendarEvent | null = null): void {
  if (event?.subscriptionId) return;
  formError.value = "";
  if (event) {
    editingEventId.value = event.id;
    const start = new Date(event.startsAt);
    const end = new Date(event.endsAt);
    form.calendarId = event.calendarId;
    form.title = event.title;
    form.location = event.location ?? "";
    form.date = isoDate(start);
    form.start = `${String(start.getHours()).padStart(2, "0")}:${String(start.getMinutes()).padStart(2, "0")}`;
    form.end = `${String(end.getHours()).padStart(2, "0")}:${String(end.getMinutes()).padStart(2, "0")}`;
    form.attendees = (event.attendees ?? []).join(", ");
    form.notes = event.notes ?? "";
  } else {
    editingEventId.value = "";
    form.calendarId = state.calendars[0]?.id ?? "";
    form.title = "";
    form.location = "";
    form.date = isoDate(date);
    form.start = "09:00";
    form.end = "10:00";
    form.attendees = "";
    form.notes = "";
  }
  editorOpen.value = true;
}

async function saveEvent(): Promise<void> {
  formError.value = "";
  if (!form.title.trim() || !form.calendarId) {
    formError.value = t("calendar.validation.required");
    return;
  }
  const startsAt = new Date(`${form.date}T${form.start}:00`);
  const endsAt = new Date(`${form.date}T${form.end}:00`);
  if (!(endsAt.getTime() > startsAt.getTime())) {
    formError.value = t("calendar.validation.endAfterStart");
    return;
  }
  saving.value = true;
  try {
    const payload = {
      title: form.title.trim(),
      location: form.location.trim(),
      startsAt: startsAt.toISOString(),
      endsAt: endsAt.toISOString(),
      allDay: false,
      attendees: form.attendees.split(/[,;\n]+/).map((item) => item.trim()).filter(Boolean),
      notes: form.notes.trim(),
    };
    if (editingEventId.value) {
      await api.patch<CalendarEvent>(`/api/v1/events/${encodeURIComponent(editingEventId.value)}`, payload);
    } else {
      await api.post<CalendarEvent>("/api/v1/events", { ...payload, calendarId: form.calendarId });
    }
    state.events = (await api.get<{ items: CalendarEvent[] }>("/api/v1/events")).items;
    addToast(editingEventId.value ? t("calendar.toast.updated") : t("calendar.toast.created"), "success");
    editorOpen.value = false;
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    saving.value = false;
  }
}

function openSubscriptionManager(): void {
  subscriptionError.value = "";
  confirmDeleteSubscriptionId.value = "";
  if (!state.calendars.some((calendar) => calendar.id === subscriptionCalendarId.value)) {
    subscriptionCalendarId.value = state.calendars[0]?.id ?? "";
  }
  subscriptionOpen.value = true;
}

async function refreshCalendarWorkspace(): Promise<void> {
  const [subscriptions, events] = await Promise.all([
    api.get<{ items: CalendarSubscription[] }>("/api/v1/calendar-subscriptions"),
    api.get<{ items: CalendarEvent[] }>("/api/v1/events"),
  ]);
  state.calendarSubscriptions = subscriptions.items;
  state.events = events.items;
}

function subscriptionErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === "ICS_FETCH_FAILED") return t("calendar.subscriptions.errors.fetch");
    if (error.code === "ICS_INVALID") return t("calendar.subscriptions.errors.invalid");
    if (error.code === "ICS_TOO_LARGE") return t("calendar.subscriptions.errors.tooLarge");
    if (error.code === "VALIDATION_ERROR") return t("calendar.subscriptions.validation");
  }
  return errorMessage(error);
}

async function createSubscription(): Promise<void> {
  subscriptionError.value = "";
  if (!subscriptionName.value.trim() || !subscriptionURL.value.trim() || !subscriptionCalendarId.value) {
    subscriptionError.value = t("calendar.subscriptions.validation");
    return;
  }
  subscriptionSaving.value = true;
  try {
    await api.post<CalendarSubscription>("/api/v1/calendar-subscriptions", {
      calendarId: subscriptionCalendarId.value,
      name: subscriptionName.value.trim(),
      url: subscriptionURL.value.trim(),
    });
    subscriptionName.value = "";
    subscriptionURL.value = "";
    await refreshCalendarWorkspace();
    addToast(t("calendar.subscriptions.toast.created"), "success");
  } catch (error) {
    subscriptionError.value = subscriptionErrorMessage(error);
  } finally {
    subscriptionSaving.value = false;
  }
}

async function toggleSubscription(subscription: CalendarSubscription): Promise<void> {
  updatingSubscriptionId.value = subscription.id;
  try {
    await api.patch<CalendarSubscription>(`/api/v1/calendar-subscriptions/${encodeURIComponent(subscription.id)}`, {
      enabled: !subscription.enabled,
    });
    await refreshCalendarWorkspace();
    addToast(t("calendar.subscriptions.toast.updated"), "success");
  } catch (error) {
    addToast(subscriptionErrorMessage(error), "danger");
  } finally {
    updatingSubscriptionId.value = "";
  }
}

async function syncSubscription(subscription: CalendarSubscription): Promise<void> {
  syncingSubscriptionId.value = subscription.id;
  try {
    await api.post<CalendarSubscription>(`/api/v1/calendar-subscriptions/${encodeURIComponent(subscription.id)}/sync`);
    await refreshCalendarWorkspace();
    addToast(t("calendar.subscriptions.toast.synced"), "success");
  } catch (error) {
    addToast(subscriptionErrorMessage(error), "danger");
    await refreshCalendarWorkspace().catch(() => undefined);
  } finally {
    syncingSubscriptionId.value = "";
  }
}

async function deleteSubscription(subscription: CalendarSubscription): Promise<void> {
  deletingSubscriptionId.value = subscription.id;
  try {
    await api.delete(`/api/v1/calendar-subscriptions/${encodeURIComponent(subscription.id)}`);
    confirmDeleteSubscriptionId.value = "";
    await refreshCalendarWorkspace();
    addToast(t("calendar.subscriptions.toast.deleted"), "success");
  } catch (error) {
    addToast(subscriptionErrorMessage(error), "danger");
  } finally {
    deletingSubscriptionId.value = "";
  }
}

function subscriptionStatus(subscription: CalendarSubscription): string {
  if (!subscription.enabled) return t("calendar.subscriptions.disabled");
  if (subscription.syncError) return t("calendar.subscriptions.syncFailed");
  return t("calendar.subscriptions.enabled");
}

function subscriptionStatusTone(subscription: CalendarSubscription): string {
  if (!subscription.enabled) return "disabled";
  if (subscription.syncError) return "error";
  return "enabled";
}

function lastSyncLabel(subscription: CalendarSubscription): string {
  if (!subscription.lastSyncedAt) return t("calendar.subscriptions.neverSynced");
  return new Intl.DateTimeFormat(locale.value, {
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  }).format(new Date(subscription.lastSyncedAt));
}
</script>

<template>
  <m.div
    layout-scroll
    class="module-view calendar-view"
    :transformPagePoint="motionPointFromViewport"
  >
    <header class="module-header">
      <div>
        <p class="eyebrow">{{ t("calendar.eyebrow") }}</p>
        <h1>{{ t("calendar.title") }}</h1>
      </div>
      <div class="module-header__actions">
        <div class="segmented-control motion-choice" role="tablist" :aria-label="t('calendar.viewLabel')">
          <button v-for="item in ['month', 'week', 'agenda'] as CalendarMode[]" :key="item" type="button" role="tab" :aria-selected="mode === item" :class="{ active: mode === item }" @click="mode = item">
            {{ item === "month" ? t("calendar.modes.month") : item === "week" ? t("calendar.modes.week") : t("calendar.modes.agenda") }}
            <MotionTabSlider
              :active="mode === item"
              layout-id="calendar-mode-slider"
              border-radius="var(--radius-sm)"
              variant="raised"
            />
          </button>
        </div>
        <button class="button button--soft button--compact" type="button" @click="openSubscriptionManager">
          <Rss :size="15" /> {{ t("calendar.subscriptions.button") }}
        </button>
        <button class="button button--primary button--compact" type="button" @click="openEditor()">
          <Plus :size="16" /> {{ t("calendar.new") }}
        </button>
      </div>
    </header>

    <div class="calendar-toolbar">
      <div class="calendar-toolbar__nav">
        <button v-if="mode !== 'agenda'" class="icon-button" type="button" :aria-label="t('calendar.previousPeriod')" @click="navigate(-1)">
          <ChevronLeft class="directional-icon" :size="18" />
        </button>
        <button v-if="mode !== 'agenda'" class="button button--quiet button--compact" type="button" @click="goToday">{{ t("calendar.today") }}</button>
        <button v-if="mode !== 'agenda'" class="icon-button" type="button" :aria-label="t('calendar.nextPeriod')" @click="navigate(1)">
          <ChevronRight class="directional-icon" :size="18" />
        </button>
        <h2>{{ heading }}</h2>
      </div>
      <div class="calendar-legend" role="group" :aria-label="t('calendar.filters.label')">
        <button
          v-for="source in calendarSources"
          :key="source.key"
          type="button"
          :class="{ 'is-hidden': isSourceHidden(source.key) }"
          :aria-pressed="!isSourceHidden(source.key)"
          :aria-label="sourceActionLabel(source.name, source.key)"
          :title="sourceActionLabel(source.name, source.key)"
          @click="toggleSource(source.key)"
        >
          <i :style="{ background: source.color }"></i>{{ source.name }}
        </button>
      </div>
    </div>

    <div class="calendar-layout">
      <section class="calendar-surface">
        <template v-if="mode === 'month'">
          <div class="month-weekdays">
            <span v-for="weekday in weekdays" :key="weekday">{{ weekday }}</span>
          </div>
          <div class="month-grid">
            <button
              v-for="day in monthDays"
              :key="day.toISOString()"
              class="month-cell"
              :class="{ 'is-outside': !isCurrentMonth(day), 'is-today': isToday(day), 'is-selected': day.toDateString() === selectedDate.toDateString() }"
              type="button"
              @click="selectedDate = day; currentDate = new Date(day.getFullYear(), day.getMonth(), day.getDate())"
              @dblclick="openEditor(day)"
            >
              <span class="month-cell__number">{{ day.getDate() }}</span>
              <span class="month-cell__events">
                <span
                  v-for="event in eventsFor(day).slice(0, 3)"
                  :key="event.id"
                  class="month-event"
                  :style="{ '--event-color': eventColor(event) }"
                  @click.stop="selectedDate = day; selectedEvent = event"
                >
                  <i></i><span>{{ shortTime(event.startsAt) }} {{ event.title }}</span>
                </span>
                <small v-if="eventsFor(day).length > 3">{{ t("calendar.moreEvents", { count: eventsFor(day).length - 3 }) }}</small>
              </span>
            </button>
          </div>
        </template>

        <template v-else-if="mode === 'week'">
          <div class="week-header">
            <span class="week-gutter"></span>
            <button
              v-for="day in weekDays"
              :key="day.toISOString()"
              class="week-day-heading"
              :class="{ 'is-today': isToday(day) }"
              type="button"
              @click="selectedDate = day"
            >
              <small>{{ weekdays[(day.getDay() + 6) % 7] }}</small>
              <strong>{{ day.getDate() }}</strong>
            </button>
          </div>
          <div class="week-grid">
            <div v-for="hour in hours" :key="hour" class="week-hour-label">{{ String(hour).padStart(2, "0") }}:00</div>
            <div class="week-columns">
              <div v-for="day in weekDays" :key="day.toISOString()" class="week-column" :class="{ 'is-today': isToday(day) }" @dblclick="openEditor(day)">
                <button
                  v-for="event in eventsFor(day)"
                  :key="event.id"
                  class="week-event"
                  :style="eventStyle(event)"
                  type="button"
                  @click.stop="selectedEvent = event"
                >
                  <strong>{{ event.title }}</strong><small>{{ shortTime(event.startsAt) }}</small>
                </button>
              </div>
            </div>
          </div>
        </template>

        <template v-else>
          <div class="agenda-list">
            <article v-for="event in upcoming" :key="event.id" class="agenda-row" @click="selectedEvent = event">
              <div class="agenda-date">
                <strong>{{ new Date(event.startsAt).getDate() }}</strong>
                <span>{{ new Intl.DateTimeFormat(locale, { month: "short" }).format(new Date(event.startsAt)) }}</span>
              </div>
              <span class="agenda-color" :style="{ background: eventColor(event) }"></span>
              <div class="agenda-copy">
                <h3>{{ event.title }}</h3>
                <p><Clock3 :size="14" /> {{ shortTime(event.startsAt) }} – {{ shortTime(event.endsAt) }} <span v-if="event.location"><MapPin :size="14" /> {{ event.location }}</span></p>
              </div>
              <button v-if="!event.subscriptionId" class="icon-button" type="button" :aria-label="t('calendar.editEvent')" @click.stop="openEditor(new Date(event.startsAt), event)"><CalendarPlus :size="17" /></button>
            </article>
            <div v-if="!upcoming.length" class="module-empty">
              <CalendarPlus :size="28" /><h3>{{ t("calendar.emptyUpcomingTitle") }}</h3><p>{{ t("calendar.emptyUpcomingBody") }}</p>
            </div>
          </div>
        </template>
      </section>

      <aside class="calendar-aside">
        <div class="aside-date">
          <p class="eyebrow">{{ t("calendar.selectedDay") }}</p>
          <h3>{{ new Intl.DateTimeFormat(locale, { weekday: "long", month: "long", day: "numeric" }).format(selectedDate) }}</h3>
          <button type="button" @click="openEditor()"><Plus :size="15" /> {{ t("calendar.addEvent") }}</button>
        </div>
        <div class="day-agenda">
          <article v-for="event in selectedDayEvents" :key="event.id" class="day-event" :style="{ '--event-color': eventColor(event) }" @click="selectedEvent = event">
            <span>{{ shortTime(event.startsAt) }}</span>
            <i></i>
            <div><strong>{{ event.title }}</strong><small v-if="event.location">{{ event.location }}</small></div>
          </article>
          <p v-if="!selectedDayEvents.length" class="day-empty">{{ t("calendar.dayEmpty") }}</p>
        </div>
        <button class="aside-upcoming-button" type="button" @click="mode = 'agenda'"><ArrowRight class="directional-icon" :size="16" /> {{ t("calendar.viewAgenda") }}</button>
      </aside>
    </div>

    <ModalShell v-if="editorOpen" :title="editingEventId ? t('calendar.editEvent') : t('calendar.new')" :eyebrow="t('calendar.dialog.eyebrow')" @close="editorOpen = false">
      <form class="stack-form" @submit.prevent="saveEvent">
        <label class="field field--prominent">
          <span>{{ t("calendar.fields.title") }}</span>
          <input v-model="form.title" autofocus :placeholder="t('calendar.placeholders.title')" />
        </label>
        <div class="form-grid form-grid--3">
          <label class="field">
            <span>{{ t("calendar.fields.date") }}</span>
            <UiDateTimePicker v-model="form.date" mode="date" :aria-label="t('calendar.fields.date')" />
          </label>
          <label class="field">
            <span>{{ t("calendar.fields.start") }}</span>
            <UiDateTimePicker v-model="form.start" mode="time" :aria-label="t('calendar.fields.start')" />
          </label>
          <label class="field">
            <span>{{ t("calendar.fields.end") }}</span>
            <UiDateTimePicker v-model="form.end" mode="time" :aria-label="t('calendar.fields.end')" />
          </label>
        </div>
        <div class="form-grid">
          <label class="field">
            <span>{{ t("calendar.fields.calendar") }}</span>
            <UiSelect
              v-model="form.calendarId"
              :options="calendarOptions"
              :aria-label="t('calendar.fields.calendar')"
            />
          </label>
          <label class="field"><span>{{ t("calendar.fields.location") }}</span><input v-model="form.location" :placeholder="t('calendar.placeholders.location')" /></label>
        </div>
        <label class="field"><span>{{ t("calendar.fields.attendees") }}</span><input v-model="form.attendees" :placeholder="t('calendar.placeholders.attendees')" /></label>
        <label class="field"><span>{{ t("calendar.fields.notes") }}</span><textarea v-model="form.notes" rows="3" :placeholder="t('calendar.placeholders.notes')"></textarea></label>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" @click="editorOpen = false">{{ t("actions.cancel") }}</button>
          <button class="button button--primary" type="submit" :disabled="saving">{{ saving ? t("common.saving") : editingEventId ? t("actions.saveChanges") : t("calendar.addEvent") }}</button>
        </div>
      </form>
    </ModalShell>

    <ModalShell
      v-if="subscriptionOpen"
      :title="t('calendar.subscriptions.title')"
      :eyebrow="t('calendar.subscriptions.eyebrow')"
      @close="subscriptionOpen = false"
    >
      <div class="subscription-manager">
        <p class="subscription-manager__intro">{{ t("calendar.subscriptions.description") }}</p>
        <form class="subscription-create" @submit.prevent="createSubscription">
          <div class="form-grid">
            <label class="field">
              <span>{{ t("calendar.subscriptions.fields.name") }}</span>
              <input v-model="subscriptionName" maxlength="120" :placeholder="t('calendar.subscriptions.placeholders.name')" />
            </label>
            <label class="field">
              <span>{{ t("calendar.fields.calendar") }}</span>
              <UiSelect
                v-model="subscriptionCalendarId"
                :options="calendarOptions"
                :aria-label="t('calendar.fields.calendar')"
              />
            </label>
          </div>
          <label class="field">
            <span>{{ t("calendar.subscriptions.fields.url") }}</span>
            <input
              v-model="subscriptionURL"
              type="url"
              inputmode="url"
              spellcheck="false"
              :placeholder="t('calendar.subscriptions.placeholders.url')"
            />
          </label>
          <p v-if="subscriptionError" class="form-error" role="alert">{{ subscriptionError }}</p>
          <div class="subscription-create__actions">
            <button class="button button--primary" type="submit" :disabled="subscriptionSaving">
              <LoaderCircle v-if="subscriptionSaving" :size="15" class="spinning" />
              <Plus v-else :size="15" />
              {{ subscriptionSaving ? t("common.saving") : t("calendar.subscriptions.create") }}
            </button>
          </div>
        </form>

        <section class="subscription-list">
          <header>
            <div>
              <h3>{{ t("calendar.subscriptions.listTitle") }}</h3>
              <p>{{ t("calendar.subscriptions.listDescription") }}</p>
            </div>
            <span>{{ state.calendarSubscriptions.length }}</span>
          </header>
          <div v-if="state.calendarSubscriptions.length" class="subscription-list__items">
            <article
              v-for="subscription in state.calendarSubscriptions"
              :key="subscription.id"
              class="subscription-row"
              :class="{ 'is-disabled': !subscription.enabled }"
            >
              <span class="subscription-row__mark" :style="{ '--subscription-color': subscription.color }">
                <Rss :size="17" />
              </span>
              <div class="subscription-row__copy">
                <header>
                  <strong>{{ subscription.name }}</strong>
                  <span class="subscription-status" :class="`subscription-status--${subscriptionStatusTone(subscription)}`">
                    {{ subscriptionStatus(subscription) }}
                  </span>
                </header>
                <p class="subscription-row__url">{{ subscription.url }}</p>
                <small>
                  {{ t("calendar.subscriptions.eventCount", { count: subscription.eventCount }, subscription.eventCount) }}
                  · {{ lastSyncLabel(subscription) }}
                </small>
                <p v-if="subscription.syncError" class="subscription-row__error">
                  <CircleAlert :size="13" /> {{ t("calendar.subscriptions.syncFailedDetail") }}
                </p>
              </div>
              <div class="subscription-row__actions">
                <button
                  class="icon-button"
                  type="button"
                  :disabled="updatingSubscriptionId === subscription.id"
                  :aria-label="subscription.enabled ? t('calendar.subscriptions.disable') : t('calendar.subscriptions.enable')"
                  :title="subscription.enabled ? t('calendar.subscriptions.disable') : t('calendar.subscriptions.enable')"
                  @click="toggleSubscription(subscription)"
                >
                  <LoaderCircle v-if="updatingSubscriptionId === subscription.id" :size="15" class="spinning" />
                  <Power v-else :size="15" />
                </button>
                <button
                  class="icon-button"
                  type="button"
                  :disabled="syncingSubscriptionId === subscription.id"
                  :aria-label="t('calendar.subscriptions.sync')"
                  :title="t('calendar.subscriptions.sync')"
                  @click="syncSubscription(subscription)"
                >
                  <RefreshCw :size="15" :class="{ spinning: syncingSubscriptionId === subscription.id }" />
                </button>
                <button
                  class="icon-button subscription-row__delete"
                  type="button"
                  :disabled="deletingSubscriptionId === subscription.id"
                  :aria-label="t('calendar.subscriptions.delete')"
                  :title="t('calendar.subscriptions.delete')"
                  @click="confirmDeleteSubscriptionId = subscription.id"
                >
                  <Trash2 :size="15" />
                </button>
              </div>
              <div v-if="confirmDeleteSubscriptionId === subscription.id" class="subscription-delete-confirm">
                <span>{{ t("calendar.subscriptions.deleteConfirm", { name: subscription.name }) }}</span>
                <div>
                  <button class="button button--ghost button--compact" type="button" @click="confirmDeleteSubscriptionId = ''">
                    <X :size="14" /> {{ t("actions.cancel") }}
                  </button>
                  <button
                    class="button button--danger button--compact"
                    type="button"
                    :disabled="deletingSubscriptionId === subscription.id"
                    @click="deleteSubscription(subscription)"
                  >
                    <LoaderCircle v-if="deletingSubscriptionId === subscription.id" :size="14" class="spinning" />
                    <Trash2 v-else :size="14" />
                    {{ t("actions.delete") }}
                  </button>
                </div>
              </div>
            </article>
          </div>
          <div v-else class="module-empty module-empty--bordered">
            <Rss :size="26" />
            <h3>{{ t("calendar.subscriptions.emptyTitle") }}</h3>
            <p>{{ t("calendar.subscriptions.emptyBody") }}</p>
          </div>
        </section>
      </div>
    </ModalShell>
  </m.div>
</template>
