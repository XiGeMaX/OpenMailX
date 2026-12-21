<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  CalendarClock,
  Check,
  CheckCircle2,
  Circle,
  Clock3,
  ListChecks,
  Plus,
  Sparkles,
  Trash2,
} from "lucide-vue-next";
import { m } from "motion-v";
import { motionPointFromViewport } from "../motion";
import ModalShell from "./ModalShell.vue";
import MotionTabSlider from "./MotionTabSlider.vue";
import UiDateTimePicker from "./UiDateTimePicker.vue";
import UiSelect from "./UiSelect.vue";
import { api } from "../api";
import { addToast, errorMessage, state } from "../workspace";
import { isoDate, shortDate } from "../format";
import type { Task } from "../types";

const { t } = useI18n();
type TaskFilter = "open" | "today" | "upcoming" | "done";
const emit = defineEmits<{ showCalendar: [] }>();
const filter = ref<TaskFilter>("open");
const editorOpen = ref(false);
const saving = ref(false);
const formError = ref("");
const form = reactive({
  taskListId: state.taskLists[0]?.id ?? "",
  title: "",
  dueAt: "",
  notes: "",
});
const taskListOptions = computed(() =>
  state.taskLists.map((list) => ({
    value: list.id,
    label: list.name,
  })),
);
const today = isoDate(new Date());

const counts = computed(() => ({
  open: state.tasks.filter((task) => !task.isCompleted).length,
  today: state.tasks.filter((task) => !task.isCompleted && task.dueAt && isoDate(new Date(task.dueAt)) === today).length,
  upcoming: state.tasks.filter((task) => !task.isCompleted && task.dueAt && new Date(task.dueAt).getTime() > Date.now()).length,
  done: state.tasks.filter((task) => task.isCompleted).length,
}));

const visibleTasks = computed(() => {
  const tasks = state.tasks.filter((task) => {
    if (filter.value === "done") return task.isCompleted;
    if (task.isCompleted) return false;
    if (filter.value === "today") return Boolean(task.dueAt && isoDate(new Date(task.dueAt)) === today);
    if (filter.value === "upcoming") return Boolean(task.dueAt && new Date(task.dueAt).getTime() > Date.now());
    return true;
  });
  return tasks.sort((left, right) => {
    const leftDue = left.dueAt ? new Date(left.dueAt).getTime() : Number.MAX_SAFE_INTEGER;
    const rightDue = right.dueAt ? new Date(right.dueAt).getTime() : Number.MAX_SAFE_INTEGER;
    return leftDue - rightDue;
  });
});

const groupedTasks = computed(() => {
  const groups = new Map<string, Task[]>();
  for (const task of visibleTasks.value) {
    const key = task.taskListId;
    groups.set(key, [...(groups.get(key) ?? []), task]);
  }
  return Array.from(groups, ([taskListId, tasks]) => ({
    taskListId,
    name: state.taskLists.find((list) => list.id === taskListId)?.name ?? t("nav.tasks"),
    tasks,
  }));
});

const completionRate = computed(() => {
  if (!state.tasks.length) return 0;
  return Math.round((counts.value.done / state.tasks.length) * 100);
});

function toggleStatFilter(next: Exclude<TaskFilter, "open">): void {
  filter.value = filter.value === next ? "open" : next;
}

function openEditor(): void {
  form.taskListId = state.taskLists[0]?.id ?? "";
  form.title = "";
  form.dueAt = "";
  form.notes = "";
  formError.value = "";
  editorOpen.value = true;
}

async function createTask(): Promise<void> {
  formError.value = "";
  if (!form.title.trim() || !form.taskListId) {
    formError.value = t("tasks.validation.required");
    return;
  }
  saving.value = true;
  try {
    const task = await api.post<Task>("/api/v1/tasks", {
      taskListId: form.taskListId,
      title: form.title.trim(),
      notes: form.notes.trim(),
      dueAt: form.dueAt ? new Date(`${form.dueAt}T18:00:00`).toISOString() : null,
    });
    state.tasks = [...state.tasks, task];
    editorOpen.value = false;
    addToast(t("tasks.toast.added"), "success");
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    saving.value = false;
  }
}

async function toggle(task: Task): Promise<void> {
  const previous = task.isCompleted;
  task.isCompleted = !task.isCompleted;
  try {
    const updated = await api.patch<Task>(`/api/v1/tasks/${task.id}`, { isCompleted: task.isCompleted });
    const index = state.tasks.findIndex((item) => item.id === task.id);
    if (index >= 0) state.tasks[index] = updated;
    if (updated.isCompleted) {
      addToast(t("tasks.toast.completed", { title: task.title }), "success", t("actions.undo"), async () => {
        const restored = await api.patch<Task>(`/api/v1/tasks/${task.id}`, { isCompleted: false });
        const target = state.tasks.findIndex((item) => item.id === task.id);
        if (target >= 0) state.tasks[target] = restored;
      });
    }
  } catch (error) {
    task.isCompleted = previous;
    addToast(errorMessage(error), "danger");
  }
}

async function remove(task: Task): Promise<void> {
  try {
    await api.delete(`/api/v1/tasks/${task.id}`);
    state.tasks = state.tasks.filter((item) => item.id !== task.id);
    addToast(t("tasks.toast.deleted"), "neutral");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

function dueLabel(task: Task): string {
  if (!task.dueAt) return t("tasks.due.anytime");
  const date = new Date(task.dueAt);
  const dateISO = isoDate(date);
  if (dateISO === today) return t("tasks.due.today");
  const tomorrow = new Date();
  tomorrow.setDate(tomorrow.getDate() + 1);
  if (dateISO === isoDate(tomorrow)) return t("tasks.due.tomorrow");
  return shortDate(date);
}

function isOverdue(task: Task): boolean {
  return Boolean(task.dueAt && !task.isCompleted && new Date(task.dueAt).getTime() < Date.now() && isoDate(new Date(task.dueAt)) !== today);
}
</script>

<template>
  <m.div
    layout-scroll
    class="module-view tasks-view"
    :transformPagePoint="motionPointFromViewport"
  >
    <header class="module-header">
      <div>
        <p class="eyebrow">{{ t("tasks.eyebrow") }}</p>
        <h1>{{ t("tasks.title") }}</h1>
      </div>
      <button class="button button--primary button--compact" type="button" @click="openEditor()">
        <Plus :size="16" /> {{ t("tasks.new") }}
      </button>
    </header>

    <div class="tasks-overview motion-choice">
      <button class="task-progress-card" type="button" @click="emit('showCalendar')">
        <span class="task-progress-ring" :style="{ '--progress': `${completionRate * 3.6}deg` }"><strong>{{ completionRate }}%</strong></span>
        <div><p class="eyebrow">{{ t("tasks.progress.eyebrow") }}</p><h2>{{ counts.open ? t("tasks.progress.remaining", { count: counts.open }) : t("tasks.progress.clear") }}</h2><p>{{ t("tasks.progress.note") }}</p></div>
        <Sparkles :size="22" />
      </button>
      <button class="task-stat" :class="{ active: filter === 'today' }" type="button" :aria-pressed="filter === 'today'" @click="toggleStatFilter('today')">
        <span><CalendarClock :size="18" /></span><div><strong>{{ counts.today }}</strong><small>{{ t("tasks.stats.dueToday") }}</small></div>
        <MotionTabSlider
          :active="filter === 'today'"
          layout-id="tasks-stat-filter-slider"
          border-radius="var(--radius-md)"
          variant="raised"
        />
      </button>
      <button class="task-stat" :class="{ active: filter === 'upcoming' }" type="button" :aria-pressed="filter === 'upcoming'" @click="toggleStatFilter('upcoming')">
        <span><Clock3 :size="18" /></span><div><strong>{{ counts.upcoming }}</strong><small>{{ t("tasks.stats.upcoming") }}</small></div>
        <MotionTabSlider
          :active="filter === 'upcoming'"
          layout-id="tasks-stat-filter-slider"
          border-radius="var(--radius-md)"
          variant="raised"
        />
      </button>
      <button class="task-stat" :class="{ active: filter === 'done' }" type="button" :aria-pressed="filter === 'done'" @click="toggleStatFilter('done')">
        <span><CheckCircle2 :size="18" /></span><div><strong>{{ counts.done }}</strong><small>{{ t("tasks.stats.completed") }}</small></div>
        <MotionTabSlider
          :active="filter === 'done'"
          layout-id="tasks-stat-filter-slider"
          border-radius="var(--radius-md)"
          variant="raised"
        />
      </button>
    </div>

    <div class="task-filter-row">
      <span class="task-sort-hint"><ListChecks :size="15" /> {{ t("tasks.sortedByDue") }}</span>
    </div>

    <div class="task-groups">
      <section v-for="group in groupedTasks" :key="group.taskListId" class="task-group">
        <header><h2>{{ group.name }}</h2><span>{{ group.tasks.length }}</span></header>
        <div class="task-list">
          <article v-for="task in group.tasks" :key="task.id" class="task-row" :class="{ 'is-done': task.isCompleted }">
            <button class="task-check" type="button" :aria-label="task.isCompleted ? t('tasks.markIncomplete') : t('tasks.complete')" @click="toggle(task)">
              <Check v-if="task.isCompleted" :size="15" :stroke-width="2.8" />
              <Circle v-else :size="20" :stroke-width="1.6" />
            </button>
            <div class="task-row__copy">
              <strong>{{ task.title }}</strong>
              <p v-if="task.notes">{{ task.notes }}</p>
            </div>
            <span class="task-due" :class="{ 'is-overdue': isOverdue(task) }"><Clock3 :size="13" /> {{ dueLabel(task) }}</span>
            <button class="icon-button icon-button--tiny task-delete" type="button" :aria-label="t('tasks.delete')" @click="remove(task)"><Trash2 :size="15" /></button>
          </article>
        </div>
      </section>
      <div v-if="!groupedTasks.length" class="module-empty">
        <CheckCircle2 :size="30" /><h3>{{ filter === 'done' ? t("tasks.emptyDoneTitle") : t("tasks.emptyOpenTitle") }}</h3><p>{{ t("tasks.emptyBody") }}</p>
      </div>
    </div>

    <ModalShell v-if="editorOpen" :title="t('tasks.new')" :eyebrow="t('tasks.dialog.eyebrow')" size="small" @close="editorOpen = false">
      <form class="stack-form" @submit.prevent="createTask">
        <label class="field field--prominent"><span>{{ t("tasks.fields.task") }}</span><input v-model="form.title" autofocus :placeholder="t('tasks.placeholders.task')" /></label>
        <div class="form-grid">
          <label class="field">
            <span>{{ t("tasks.fields.list") }}</span>
            <UiSelect
              v-model="form.taskListId"
              :options="taskListOptions"
              :aria-label="t('tasks.fields.list')"
            />
          </label>
          <label class="field">
            <span>{{ t("tasks.fields.dueDate") }}</span>
            <UiDateTimePicker
              v-model="form.dueAt"
              mode="date"
              clearable
              :aria-label="t('tasks.fields.dueDate')"
            />
          </label>
        </div>
        <label class="field"><span>{{ t("tasks.fields.notes") }}</span><textarea v-model="form.notes" rows="3" :placeholder="t('tasks.placeholders.notes')"></textarea></label>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" @click="editorOpen = false">{{ t("actions.cancel") }}</button>
          <button class="button button--primary" type="submit" :disabled="saving">{{ saving ? t("tasks.adding") : t("tasks.add") }}</button>
        </div>
      </form>
    </ModalShell>
  </m.div>
</template>
