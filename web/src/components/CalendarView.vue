<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  ArrowLeft,
  ArrowRight,
  CalendarPlus,
  ChevronLeft,
  ChevronRight,
  Clock3,
  MapPin,
  Plus,
  Users,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import UiDateTimePicker from "./UiDateTimePicker.vue";
import UiSelect from "./UiSelect.vue";
import { api } from "../api";
import { addToast, errorMessage, state } from "../workspace";
import { isoDate, shortTime } from "../format";
import type { CalendarEvent } from "../types";

const { t, locale } = useI18n();
type CalendarMode = "month" | "week" | "agenda";
const mode = ref<CalendarMode>("month");
const today = new Date();
const currentDate = ref(new Date(today.getFullYear(), today.getMonth(), today.getDate()));
const selectedDate = ref(new Date(today.getFullYear(), today.getMonth(), today.getDate()));
const selectedEvent = ref<CalendarEvent | null>(null);
const editingEventId = ref("");
const editorOpen = ref(false);
const saving = ref(false);
const formError = ref("");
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
  [...state.events]
    .filter((event) => new Date(event.endsAt).getTime() >= Date.now() - 86_400_000)
    .sort((left, right) => +new Date(left.startsAt) - +new Date(right.startsAt))
    .slice(0, 6),
);

const selectedDayEvents = computed(() =>
  state.events
    .filter((event) => isoDate(new Date(event.startsAt)) === isoDate(selectedDate.value))
    .sort((left, right) => +new Date(left.startsAt) - +new Date(right.startsAt)),
);

const calendarColor = computed(() => new Map(state.calendars.map((calendar) => [calendar.id, calendar.color])));

function isToday(date: Date): boolean {
  return date.toDateString() === today.toDateString();
}

function isCurrentMonth(date: Date): boolean {
  return date.getMonth() === currentDate.value.getMonth();
}

function eventsFor(date: Date): CalendarEvent[] {
  return state.events
    .filter((event) => isoDate(new Date(event.startsAt)) === isoDate(date))
    .sort((left, right) => +new Date(left.startsAt) - +new Date(right.startsAt));
}

function eventStyle(event: CalendarEvent): Record<string, string> {
  const start = new Date(event.startsAt);
  const end = new Date(event.endsAt);
  const startMinutes = start.getHours() * 60 + start.getMinutes() - 8 * 60;
  const duration = Math.max(35, (end.getTime() - start.getTime()) / 60_000);
  const color = calendarColor.value.get(event.calendarId) ?? "#2563d9";
  return {
    top: `${Math.max(0, startMinutes * 0.75)}px`,
    height: `${Math.max(36, duration * 0.75)}px`,
    "--event-color": color,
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
</script>

<template>
  <div class="module-view calendar-view">
    <header class="module-header">
      <div>
        <p class="eyebrow">{{ t("calendar.eyebrow") }}</p>
        <h1>{{ t("calendar.title") }}</h1>
      </div>
      <div class="module-header__actions">
        <div class="segmented-control" role="tablist" :aria-label="t('calendar.viewLabel')">
          <button v-for="item in ['month', 'week', 'agenda'] as CalendarMode[]" :key="item" type="button" :class="{ active: mode === item }" @click="mode = item">
            {{ item === "month" ? t("calendar.modes.month") : item === "week" ? t("calendar.modes.week") : t("calendar.modes.agenda") }}
          </button>
        </div>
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
      <div class="calendar-legend">
        <span v-for="calendar in state.calendars.slice(0, 4)" :key="calendar.id"><i :style="{ background: calendar.color }"></i>{{ calendar.name }}</span>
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
                  :style="{ '--event-color': calendarColor.get(event.calendarId) || '#2563d9' }"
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
              <span class="agenda-color" :style="{ background: calendarColor.get(event.calendarId) }"></span>
              <div class="agenda-copy">
                <h3>{{ event.title }}</h3>
                <p><Clock3 :size="14" /> {{ shortTime(event.startsAt) }} – {{ shortTime(event.endsAt) }} <span v-if="event.location"><MapPin :size="14" /> {{ event.location }}</span></p>
              </div>
              <button class="icon-button" type="button" :aria-label="t('calendar.editEvent')" @click.stop="openEditor(new Date(event.startsAt), event)"><CalendarPlus :size="17" /></button>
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
          <article v-for="event in selectedDayEvents" :key="event.id" class="day-event" :style="{ '--event-color': calendarColor.get(event.calendarId) }" @click="selectedEvent = event">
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
  </div>
</template>
