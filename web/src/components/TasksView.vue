<script setup lang="ts">
import { computed, reactive, ref } from "vue";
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
import ModalShell from "./ModalShell.vue";
import { api } from "../api";
import { addToast, errorMessage, state } from "../workspace";
import { isoDate } from "../format";
import type { Task } from "../types";

type TaskFilter = "open" | "today" | "upcoming" | "done";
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
    name: state.taskLists.find((list) => list.id === taskListId)?.name ?? "任务",
    tasks,
  }));
});

const completionRate = computed(() => {
  if (!state.tasks.length) return 0;
  return Math.round((counts.value.done / state.tasks.length) * 100);
});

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
    formError.value = "请填写任务标题并选择列表。";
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
    addToast("任务已添加。", "success");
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
      addToast(`已完成“${task.title}”`, "success", "撤销", async () => {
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
    addToast("任务已删除。", "neutral");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

function dueLabel(task: Task): string {
  if (!task.dueAt) return "随时";
  const date = new Date(task.dueAt);
  const dateISO = isoDate(date);
  if (dateISO === today) return "今天";
  const tomorrow = new Date();
  tomorrow.setDate(tomorrow.getDate() + 1);
  if (dateISO === isoDate(tomorrow)) return "明天";
  return new Intl.DateTimeFormat("zh-CN", { month: "short", day: "numeric" }).format(date);
}

function isOverdue(task: Task): boolean {
  return Boolean(task.dueAt && !task.isCompleted && new Date(task.dueAt).getTime() < Date.now() && isoDate(new Date(task.dueAt)) !== today);
}
</script>

<template>
  <div class="module-view tasks-view">
    <header class="module-header">
      <div>
        <p class="eyebrow">SMALL STEPS, CLEAR MIND</p>
        <h1>任务</h1>
      </div>
      <button class="button button--primary button--compact" type="button" @click="openEditor()">
        <Plus :size="16" /> 新建任务
      </button>
    </header>

    <div class="tasks-overview">
      <div class="task-progress-card">
        <span class="task-progress-ring" :style="{ '--progress': `${completionRate * 3.6}deg` }"><strong>{{ completionRate }}%</strong></span>
        <div><p class="eyebrow">TODAY'S RHYTHM</p><h2>{{ counts.open ? `还有 ${counts.open} 件小事` : "今天的清单很轻" }}</h2><p>每完成一项，节奏就更清楚一点。</p></div>
        <Sparkles :size="22" />
      </div>
      <button class="task-stat" :class="{ active: filter === 'today' }" type="button" @click="filter = 'today'">
        <span><CalendarClock :size="18" /></span><div><strong>{{ counts.today }}</strong><small>今天到期</small></div>
      </button>
      <button class="task-stat" :class="{ active: filter === 'upcoming' }" type="button" @click="filter = 'upcoming'">
        <span><Clock3 :size="18" /></span><div><strong>{{ counts.upcoming }}</strong><small>即将到来</small></div>
      </button>
      <button class="task-stat" :class="{ active: filter === 'done' }" type="button" @click="filter = 'done'">
        <span><CheckCircle2 :size="18" /></span><div><strong>{{ counts.done }}</strong><small>已经完成</small></div>
      </button>
    </div>

    <div class="task-filter-row">
      <div class="segmented-control">
        <button type="button" :class="{ active: filter === 'open' }" @click="filter = 'open'">全部待办 <span>{{ counts.open }}</span></button>
        <button type="button" :class="{ active: filter === 'today' }" @click="filter = 'today'">今天</button>
        <button type="button" :class="{ active: filter === 'upcoming' }" @click="filter = 'upcoming'">即将到来</button>
        <button type="button" :class="{ active: filter === 'done' }" @click="filter = 'done'">已完成</button>
      </div>
      <span class="task-sort-hint"><ListChecks :size="15" /> 按到期时间排列</span>
    </div>

    <div class="task-groups">
      <section v-for="group in groupedTasks" :key="group.taskListId" class="task-group">
        <header><h2>{{ group.name }}</h2><span>{{ group.tasks.length }}</span></header>
        <div class="task-list">
          <article v-for="task in group.tasks" :key="task.id" class="task-row" :class="{ 'is-done': task.isCompleted }">
            <button class="task-check" type="button" :aria-label="task.isCompleted ? '标记为未完成' : '完成任务'" @click="toggle(task)">
              <Check v-if="task.isCompleted" :size="15" :stroke-width="2.8" />
              <Circle v-else :size="20" :stroke-width="1.6" />
            </button>
            <div class="task-row__copy">
              <strong>{{ task.title }}</strong>
              <p v-if="task.notes">{{ task.notes }}</p>
            </div>
            <span class="task-due" :class="{ 'is-overdue': isOverdue(task) }"><Clock3 :size="13" /> {{ dueLabel(task) }}</span>
            <button class="icon-button icon-button--tiny task-delete" type="button" aria-label="删除任务" @click="remove(task)"><Trash2 :size="15" /></button>
          </article>
        </div>
      </section>
      <div v-if="!groupedTasks.length" class="module-empty">
        <CheckCircle2 :size="30" /><h3>{{ filter === 'done' ? "还没有完成的任务" : "清单已经清空" }}</h3><p>新的想法可以随时从右上角添加。</p>
      </div>
    </div>

    <ModalShell v-if="editorOpen" title="新建任务" eyebrow="TASK" size="small" @close="editorOpen = false">
      <form class="stack-form" @submit.prevent="createTask">
        <label class="field field--prominent"><span>任务</span><input v-model="form.title" autofocus placeholder="接下来要做什么？" /></label>
        <div class="form-grid">
          <label class="field">
            <span>列表</span>
            <select v-model="form.taskListId"><option v-for="list in state.taskLists" :key="list.id" :value="list.id">{{ list.name }}</option></select>
          </label>
          <label class="field"><span>到期日</span><input v-model="form.dueAt" type="date" /></label>
        </div>
        <label class="field"><span>备注</span><textarea v-model="form.notes" rows="3" placeholder="补充一点上下文"></textarea></label>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" @click="editorOpen = false">取消</button>
          <button class="button button--primary" type="submit" :disabled="saving">{{ saving ? "正在添加…" : "添加任务" }}</button>
        </div>
      </form>
    </ModalShell>
  </div>
</template>
