import { computed, reactive } from "vue";
import { api, ApiError, ensureConnection, subscribeEvents } from "./api";
import type {
  Account,
  ApiToken,
  ApprovalRequest,
  AuditEvent,
  Backup,
  Bootstrap,
  Calendar,
  CalendarEvent,
  Contact,
  Folder,
  McpGrant,
  OutboxItem,
  Task,
  TaskList,
  Thread,
  ThreadDetail,
  ThreadPage,
  WorkspaceEvent,
} from "./types";

export interface MailScope {
  accountId: string;
  folderId: string;
  role: string;
  view: string;
}

export interface Toast {
  id: number;
  message: string;
  tone: "neutral" | "success" | "danger";
  actionLabel?: string;
  action?: () => void | Promise<void>;
}

const emptyBootstrap: Bootstrap = {
  accounts: 0,
  threads: 0,
  unread: 0,
  upcomingEvents: 0,
  openTasks: 0,
  isEmpty: true,
};

export const state = reactive({
  ready: false,
  connecting: true,
  bootError: "",
  bootstrap: { ...emptyBootstrap } as Bootstrap,
  accounts: [] as Account[],
  folders: [] as Folder[],
  threads: [] as Thread[],
  nextCursor: "",
  threadsLoading: false,
  selectedThreadId: "",
  selectedThread: null as ThreadDetail | null,
  threadLoading: false,
  searchQuery: "",
  mailScope: { accountId: "", folderId: "", role: "inbox", view: "" } as MailScope,
  calendars: [] as Calendar[],
  events: [] as CalendarEvent[],
  contacts: [] as Contact[],
  taskLists: [] as TaskList[],
  tasks: [] as Task[],
  outbox: [] as OutboxItem[],
  grants: [] as McpGrant[],
  apiTokens: [] as ApiToken[],
  backups: [] as Backup[],
  approvals: [] as ApprovalRequest[],
  audit: [] as AuditEvent[],
  toasts: [] as Toast[],
  online: true,
});

let toastSequence = 0;
let initialized = false;
let refreshTimer: number | undefined;
let eventAbort: AbortController | undefined;

export const pendingApprovals = computed(() => state.approvals.filter((item) => item.status === "pending"));
export const activeGrants = computed(() => state.grants.filter((item) => item.status === "active"));

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) return error.message;
  if (error instanceof Error) return error.message;
  return "操作未完成，请稍后重试。";
}

export function addToast(
  message: string,
  tone: Toast["tone"] = "neutral",
  actionLabel?: string,
  action?: () => void | Promise<void>,
): void {
  const id = ++toastSequence;
  state.toasts.push({ id, message, tone, actionLabel, action });
  window.setTimeout(() => dismissToast(id), action ? 7000 : 4200);
}

export function dismissToast(id: number): void {
  const index = state.toasts.findIndex((toast) => toast.id === id);
  if (index >= 0) state.toasts.splice(index, 1);
}

async function parallelLoad<T>(path: string, fallback: T): Promise<T> {
  try {
    return await api.get<T>(path);
  } catch {
    return fallback;
  }
}

export async function loadWorkspace(showSkeleton = false): Promise<void> {
  if (showSkeleton) state.connecting = true;
  const [
    bootstrap,
    accounts,
    calendars,
    events,
    contacts,
    taskLists,
    tasks,
    outbox,
    grants,
    tokens,
    backups,
    approvals,
    audit,
  ] = await Promise.all([
    api.get<Bootstrap>("/api/v1/bootstrap"),
    api.get<{ items: Account[] }>("/api/v1/accounts").then((result) => result.items),
    parallelLoad<{ items: Calendar[] }>("/api/v1/calendars", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: CalendarEvent[] }>("/api/v1/events", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: Contact[] }>("/api/v1/contacts", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: TaskList[] }>("/api/v1/task-lists", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: Task[] }>("/api/v1/tasks", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: OutboxItem[] }>("/api/v1/outbox", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: McpGrant[] }>("/api/v1/mcp-grants", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: ApiToken[] }>("/api/v1/api-tokens", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: Backup[] }>("/api/v1/backups", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: ApprovalRequest[] }>("/api/v1/approvals", { items: [] }).then((result) => result.items),
    parallelLoad<{ items: AuditEvent[] }>("/api/v1/audit?limit=60", { items: [] }).then((result) => result.items),
  ]);
  state.bootstrap = bootstrap;
  state.accounts = accounts;
  state.calendars = calendars;
  state.events = events;
  state.contacts = contacts;
  state.taskLists = taskLists;
  state.tasks = tasks;
  state.outbox = outbox;
  state.grants = grants;
  state.apiTokens = tokens;
  state.backups = backups;
  state.approvals = approvals;
  state.audit = audit;
  const folderGroups = await Promise.all(
    accounts.map((account) =>
      parallelLoad<{ items: Folder[] }>(`/api/v1/accounts/${encodeURIComponent(account.id)}/folders`, {
        items: [],
      }).then((result) => result.items),
    ),
  );
  state.folders = folderGroups.flat();
  if (state.ready) await loadThreads();
  else await loadThreads();
  state.ready = true;
  state.connecting = false;
}

export async function initializeWorkspace(): Promise<void> {
  if (initialized) return;
  initialized = true;
  try {
    state.connecting = true;
    state.bootError = "";
    await ensureConnection();
    await loadWorkspace();
    startEventStream();
  } catch (error) {
    state.bootError = errorMessage(error);
    state.connecting = false;
    initialized = false;
  }
}

export async function retryConnection(): Promise<void> {
  initialized = false;
  await initializeWorkspace();
}

export async function refreshWorkspace(): Promise<void> {
  await loadWorkspace();
}

export async function loadThreads(append = false): Promise<void> {
  if (!state.accounts.length && !append) {
    state.threads = [];
    state.nextCursor = "";
    return;
  }
  state.threadsLoading = true;
  try {
    const query = new URLSearchParams();
    query.set("limit", "48");
    if (state.mailScope.accountId) query.set("accountId", state.mailScope.accountId);
    if (state.mailScope.folderId) query.set("folderId", state.mailScope.folderId);
    else if (state.mailScope.role) query.set("role", state.mailScope.role);
    if (state.mailScope.view) query.set("view", state.mailScope.view);
    if (state.searchQuery.trim()) query.set("q", state.searchQuery.trim());
    if (append && state.nextCursor) query.set("cursor", state.nextCursor);
    const page = await api.get<ThreadPage>(`/api/v1/threads?${query.toString()}`);
    state.threads = append ? [...state.threads, ...page.items] : page.items;
    state.nextCursor = page.nextCursor ?? "";
    const selected = state.threads.find((thread) => thread.id === state.selectedThreadId);
    if (!selected && state.selectedThreadId) {
      state.selectedThreadId = "";
      state.selectedThread = null;
    }
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    state.threadsLoading = false;
  }
}

export async function selectThread(threadId: string): Promise<void> {
  state.selectedThreadId = threadId;
  state.threadLoading = true;
  try {
    const detail = await api.get<ThreadDetail>(`/api/v1/threads/${encodeURIComponent(threadId)}`);
    if (state.selectedThreadId !== threadId) return;
    state.selectedThread = detail;
    if (!detail.thread.isRead) {
      const updated = await api.patch<ThreadDetail>(`/api/v1/threads/${encodeURIComponent(threadId)}`, {
        isRead: true,
      });
      state.selectedThread = updated;
      const index = state.threads.findIndex((thread) => thread.id === threadId);
      if (index >= 0) state.threads[index] = updated.thread;
    }
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    if (state.selectedThreadId === threadId) state.threadLoading = false;
  }
}

export async function updateThread(
  threadId: string,
  payload: { isRead?: boolean; isFlagged?: boolean; folderId?: string },
): Promise<ThreadDetail | null> {
  try {
    const result = await api.patch<ThreadDetail>(`/api/v1/threads/${encodeURIComponent(threadId)}`, payload);
    const index = state.threads.findIndex((thread) => thread.id === threadId);
    if (index >= 0) state.threads[index] = result.thread;
    if (state.selectedThreadId === threadId) state.selectedThread = result;
    return result;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

export async function seedDemo(): Promise<void> {
  state.connecting = true;
  try {
    await api.post("/api/v1/demo/seed");
    await loadWorkspace();
    addToast("演示工作区已准备好。", "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    state.connecting = false;
  }
}

export async function createLocalWorkspace(name: string, email: string): Promise<Account | null> {
  try {
    const account = await api.post<Account>("/api/v1/accounts", {
      provider: "local",
      name,
      email,
      accent: "#2563d9",
      capabilities: ["mail", "calendar", "contacts", "tasks"],
    });
    await loadWorkspace();
    state.bootstrap.isEmpty = false;
    addToast("本地工作区已创建。", "success");
    return account;
  } catch (error) {
    addToast(errorMessage(error), "danger");
    return null;
  }
}

export async function reloadSettings(): Promise<void> {
  const [grants, tokens, backups, approvals, audit] = await Promise.all([
    parallelLoad<{ items: McpGrant[] }>("/api/v1/mcp-grants", { items: [] }),
    parallelLoad<{ items: ApiToken[] }>("/api/v1/api-tokens", { items: [] }),
    parallelLoad<{ items: Backup[] }>("/api/v1/backups", { items: [] }),
    parallelLoad<{ items: ApprovalRequest[] }>("/api/v1/approvals", { items: [] }),
    parallelLoad<{ items: AuditEvent[] }>("/api/v1/audit?limit=60", { items: [] }),
  ]);
  state.grants = grants.items;
  state.apiTokens = tokens.items;
  state.backups = backups.items;
  state.approvals = approvals.items;
  state.audit = audit.items;
}

function scheduleRefresh(event: WorkspaceEvent): void {
  window.clearTimeout(refreshTimer);
  refreshTimer = window.setTimeout(async () => {
    const prefix = event.type.split(".")[0];
    try {
      if (prefix === "thread" || prefix === "draft" || prefix === "outbox") {
        await loadThreads();
        if (state.selectedThreadId) await selectThread(state.selectedThreadId);
        state.bootstrap = await api.get<Bootstrap>("/api/v1/bootstrap");
      } else if (prefix === "event") {
        state.events = (await api.get<{ items: CalendarEvent[] }>("/api/v1/events")).items;
      } else if (prefix === "task") {
        state.tasks = (await api.get<{ items: Task[] }>("/api/v1/tasks")).items;
      } else if (prefix === "contact") {
        state.contacts = (await api.get<{ items: Contact[] }>("/api/v1/contacts")).items;
      } else {
        await reloadSettings();
        if (prefix === "backup") state.bootstrap = await api.get<Bootstrap>("/api/v1/bootstrap");
      }
    } catch {
      // The foreground operation already reports failures; SSE refresh is best effort.
    }
  }, 180);
}

function startEventStream(): void {
  eventAbort?.abort();
  eventAbort = new AbortController();
  void subscribeEvents(
    eventAbort.signal,
    (event) => {
      state.online = true;
      scheduleRefresh(event);
    },
    () => {
      state.online = false;
      window.setTimeout(() => {
        if (eventAbort && !eventAbort.signal.aborted && initialized) startEventStream();
      }, 2400);
    },
  );
}
