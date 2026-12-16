<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import {
  Activity,
  ArchiveRestore,
  ArrowLeft,
  BellRing,
  Check,
  CheckCircle2,
  ChevronRight,
  CircleAlert,
  CloudCog,
  Code2,
  Contrast,
  DatabaseBackup,
  Download,
  Eye,
  FileKey2,
  Globe2,
  HardDrive,
  History,
  KeyRound,
  Languages,
  LoaderCircle,
  LockKeyhole,
  Mail,
  MonitorCog,
  Moon,
  Palette,
  Plus,
  RefreshCw,
  RotateCcw,
  Send,
  ServerCog,
  ShieldAlert,
  ShieldCheck,
  Sun,
  Trash2,
  Unplug,
  WandSparkles,
} from "lucide-vue-next";
import GrantDialog from "./GrantDialog.vue";
import TokenDialog from "./TokenDialog.vue";
import { api } from "../api";
import { locale, setLocale, type Locale } from "../i18n";
import {
  addToast,
  disconnectAccount,
  errorMessage,
  reloadSettings,
  retryOutboxItem,
  state,
  syncAccount,
} from "../workspace";
import { fileSize, relativeTime } from "../format";
import type { Account, AccountConnection, ApprovalRequest, Backup, McpGrant, OutboxItem, ThemeMode } from "../types";

type SettingsSection = "accounts" | "access" | "rest" | "backups" | "approvals" | "audit" | "appearance";
const emit = defineEmits<{ back: []; compose: []; connect: []; manage: [account: Account] }>();
const section = ref<SettingsSection>("accounts");
const grantDialog = ref(false);
const tokenDialog = ref(false);
const creatingBackup = ref(false);
const verifyingBackup = ref("");
const syncingAccountId = ref("");
const disconnectingAccountId = ref("");
const confirmDisconnectId = ref("");
const retryingOutboxId = ref("");
const theme = ref<ThemeMode>((localStorage.getItem("openmailx-theme") as ThemeMode) || "system");
const reducedMotion = ref(localStorage.getItem("openmailx-motion") === "reduced");
const reducedTransparency = ref(localStorage.getItem("openmailx-transparency") === "reduced");
const highContrast = ref(localStorage.getItem("openmailx-contrast") === "high");
const baseUrl = computed(() => api.baseUrl());
const pendingApprovals = computed(() => state.approvals.filter((item) => item.status === "pending"));
const activeGrants = computed(() => state.grants.filter((item) => item.status === "active"));
const navItems = [
  { id: "accounts" as SettingsSection, label: "账户与同步", note: "IMAP、SMTP 与发送队列", icon: Mail },
  { id: "access" as SettingsSection, label: "MCP 与访问", note: "三级权限与桌面审批", icon: ShieldCheck },
  { id: "rest" as SettingsSection, label: "REST API", note: "本地端点与 API 令牌", icon: Code2 },
  { id: "backups" as SettingsSection, label: "备份", note: "加密快照与校验", icon: DatabaseBackup },
  { id: "approvals" as SettingsSection, label: "桌面审批", note: "等待你确认的操作", icon: BellRing, badge: () => pendingApprovals.value.length },
  { id: "audit" as SettingsSection, label: "活动记录", note: "本机操作审计", icon: Activity },
  { id: "appearance" as SettingsSection, label: "外观", note: "明暗、材质与语言", icon: Palette },
];

const sectionTitle = computed(() => navItems.find((item) => item.id === section.value)?.label ?? "设置");
const accountByID = computed(() => new Map(state.accounts.map((account) => [account.id, account])));
const connectionByAccount = computed(
  () => new Map(state.connections.map((connection) => [connection.accountId, connection])),
);
const tierLabel = (tier: string) => (tier === "BASIC" ? "基础" : tier === "ADVANCED" ? "进阶" : "完全");
const actionLabel: Record<string, string> = {
  "mcp_grant.create": "创建 MCP 授权",
  "mcp_grant.revoke": "撤销 MCP 授权",
  "api_token.revoke": "撤销 API 令牌",
  "setting.update": "修改本地配置",
  "mail.send": "发送邮件",
  "thread.update": "更新邮件状态",
  "event.create": "创建日程",
  "event.update": "更新日程",
  "event.delete": "删除日程",
  "contact.create": "创建联系人",
  "contact.update": "更新联系人",
  "contact.delete": "删除联系人",
  "task.create": "创建任务",
  "task.update": "更新任务",
  "task.delete": "删除任务",
  "backup.create": "创建备份",
  "backup.verify": "校验备份",
  "approval.request": "请求桌面确认",
  "approval.approved": "批准操作",
  "approval.denied": "拒绝操作",
  "account.imap.create": "连接 IMAP 邮箱",
  "account.imap.update": "更新邮箱连接",
  "account.imap.disconnect": "断开邮箱账户",
  "account.sync.request": "手动同步邮箱",
  "outbox.retry": "重试发送邮件",
};

function connectionFor(account: Account): AccountConnection | undefined {
  return connectionByAccount.value.get(account.id);
}

function syncLabel(account: Account): string {
  if (account.provider !== "imap") return "本地工作区";
  const connection = connectionFor(account);
  if (!connection || !connection.enabled || connection.syncState === "disconnected") return "已断开";
  if (connection.syncState === "syncing" || account.status === "syncing") return "正在同步";
  if (connection.syncState === "error" || connection.lastSyncError) return "同步遇到问题";
  if (connection.lastSyncAt) return "已同步";
  return "等待首次同步";
}

function syncTone(account: Account): string {
  if (account.provider !== "imap") return "local";
  const connection = connectionFor(account);
  if (!connection || !connection.enabled || connection.syncState === "disconnected") return "off";
  if (connection.syncState === "syncing" || account.status === "syncing") return "busy";
  if (connection.syncState === "error" || connection.lastSyncError) return "error";
  if (connection.lastSyncAt) return "ok";
  return "waiting";
}

function securityLabel(value: string): string {
  return value === "starttls" ? "STARTTLS" : "TLS";
}

async function requestSync(account: Account): Promise<void> {
  syncingAccountId.value = account.id;
  await syncAccount(account.id);
  syncingAccountId.value = "";
}

async function confirmDisconnect(account: Account): Promise<void> {
  disconnectingAccountId.value = account.id;
  const disconnected = await disconnectAccount(account.id);
  disconnectingAccountId.value = "";
  if (disconnected) confirmDisconnectId.value = "";
}

function openAccountManager(account: Account): void {
  emit("manage", account);
}

function outboxStatusLabel(status: string): string {
  const labels: Record<string, string> = {
    queued: "等待发送",
    sending: "正在发送",
    retry: "等待重试",
    failed: "发送失败",
    unknown: "状态待确认",
    sent: "已发送",
  };
  return labels[status] ?? status;
}

function outboxTone(status: string): string {
  if (status === "sent") return "ok";
  if (status === "failed" || status === "unknown") return "error";
  if (status === "queued" || status === "sending" || status === "retry") return "busy";
  return "waiting";
}

function canRetryOutbox(item: OutboxItem): boolean {
  return item.status === "failed" || item.status === "retry";
}

async function retryOutbox(item: OutboxItem): Promise<void> {
  retryingOutboxId.value = item.id;
  await retryOutboxItem(item.id);
  retryingOutboxId.value = "";
}

function applyAppearance(): void {
  if (theme.value === "system") delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = theme.value;
  if (reducedMotion.value) document.documentElement.dataset.motion = "reduced";
  else delete document.documentElement.dataset.motion;
  if (reducedTransparency.value) document.documentElement.dataset.transparency = "reduced";
  else delete document.documentElement.dataset.transparency;
  if (highContrast.value) document.documentElement.dataset.contrast = "high";
  else delete document.documentElement.dataset.contrast;
  localStorage.setItem("openmailx-theme", theme.value);
  localStorage.setItem("openmailx-motion", reducedMotion.value ? "reduced" : "full");
  localStorage.setItem("openmailx-transparency", reducedTransparency.value ? "reduced" : "full");
  localStorage.setItem("openmailx-contrast", highContrast.value ? "high" : "normal");
}

watch([theme, reducedMotion, reducedTransparency, highContrast], applyAppearance);
onMounted(applyAppearance);

async function revokeGrant(grant: McpGrant): Promise<void> {
  try {
    await api.delete(`/api/v1/mcp-grants/${grant.id}`);
    await reloadSettings();
    addToast(`“${grant.name}”的访问已立即撤销。`, "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function revokeToken(id: string): Promise<void> {
  try {
    await api.delete(`/api/v1/api-tokens/${id}`);
    await reloadSettings();
    addToast("REST 令牌已撤销。", "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function createBackup(): Promise<void> {
  creatingBackup.value = true;
  try {
    const backup = await api.post<Backup>("/api/v1/backups");
    await reloadSettings();
    addToast(`备份 ${backup.filename} 已创建并通过校验。`, "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    creatingBackup.value = false;
  }
}

async function verifyBackup(backup: Backup): Promise<void> {
  verifyingBackup.value = backup.filename;
  try {
    await api.post(`/api/v1/backups/${encodeURIComponent(backup.filename)}/verify`);
    addToast("加密备份完整性校验通过。", "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    verifyingBackup.value = "";
  }
}

async function downloadBackup(backup: Backup): Promise<void> {
  try {
    await api.download(`/api/v1/backups/${encodeURIComponent(backup.filename)}/download`, backup.filename);
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function decideApproval(approval: ApprovalRequest, approve: boolean): Promise<void> {
  try {
    await api.post(`/api/v1/approvals/${approval.id}/decision`, { approve });
    await reloadSettings();
    addToast(approve ? "已批准；MCP 客户端可以重试这次操作。" : "已拒绝这次操作。", approve ? "success" : "neutral");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

async function copyEndpoint(path: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(`${baseUrl.value}${path}`);
    addToast("端点地址已复制。", "success");
  } catch {
    addToast("无法访问剪贴板。", "danger");
  }
}

function changeLocale(value: Locale): void {
  setLocale(value);
}

const endpoints = [
  ["POST", "/api/v1/accounts/imap", "验证并加密保存 IMAP / SMTP 连接"],
  ["PATCH/DELETE", "/api/v1/accounts/{id}/connection", "修改、重连或断开邮箱连接"],
  ["POST", "/api/v1/accounts/{id}/sync", "立即同步服务器邮件"],
  ["GET", "/api/v1/threads", "会话列表、游标分页、搜索与过滤"],
  ["GET/PATCH", "/api/v1/threads/{id}", "阅读会话与更新已读、标记、文件夹"],
  ["POST", "/api/v1/drafts", "创建未发送草稿"],
  ["POST", "/api/v1/outbox", "幂等发送与定时发送"],
  ["POST", "/api/v1/outbox/{id}/retry", "重试确定尚未发送的邮件"],
  ["GET", "/api/v1/attachments/{id}/download", "下载账户范围内的邮件附件"],
  ["GET/POST", "/api/v1/events", "日程查询与创建"],
  ["GET/POST", "/api/v1/contacts", "联系人查询与创建"],
  ["GET/POST", "/api/v1/tasks", "任务查询与创建"],
  ["GET/POST", "/api/v1/mcp-grants", "管理 MCP 连接与权限"],
  ["GET/POST", "/api/v1/backups", "创建、校验与下载加密备份"],
  ["GET", "/api/v1/events/stream", "SSE 实时工作区事件"],
];
</script>

<template>
  <div class="settings-view">
    <header class="settings-header">
      <button class="button button--quiet button--compact" type="button" @click="emit('back')"><ArrowLeft :size="16" /> 返回工作区</button>
      <div><p class="eyebrow">LOCAL CONTROL</p><h1>{{ sectionTitle }}</h1></div>
      <span class="settings-local-badge"><LockKeyhole :size="14" /> 仅本机可用</span>
    </header>

    <div class="settings-layout">
      <aside class="settings-nav">
        <p class="eyebrow">SETTINGS</p>
        <button v-for="item in navItems" :key="item.id" type="button" :class="{ active: section === item.id }" @click="section = item.id">
          <span class="settings-nav__icon"><component :is="item.icon" :size="18" /></span>
          <span><strong>{{ item.label }}</strong><small>{{ item.note }}</small></span>
          <span v-if="item.badge?.()" class="settings-nav__badge">{{ item.badge?.() }}</span>
          <ChevronRight v-else :size="15" />
        </button>
        <div class="settings-nav__foot">
          <ShieldCheck :size="18" /><p><strong>OpenMailX 0.2</strong><small>加密数据库 · 本机回环</small></p>
        </div>
      </aside>

      <main class="settings-content">
        <Transition name="settings-panel" mode="out-in">
          <div v-if="section === 'accounts'" key="accounts" class="settings-panel">
            <section class="settings-intro settings-intro--accounts">
              <div>
                <p class="eyebrow">MAIL CONNECTIONS</p>
                <h2>多个邮箱，一条安静的本地链路。</h2>
                <p>OpenMailX 通过标准 IMAP 与 SMTP 直接连接邮箱。凭据只保存在当前设备的加密数据库中，不经过 Wino 或 OpenMailX 云端。</p>
              </div>
              <button class="button button--primary" type="button" @click="emit('connect')">
                <Plus :size="17" /> 连接邮箱
              </button>
            </section>

            <div class="section-heading">
              <div>
                <h3>邮箱账户</h3>
                <p>{{ state.accounts.length }} 个账户 · {{ state.connections.filter((item) => item.enabled).length }} 个服务器连接正在工作</p>
              </div>
            </div>

            <div v-if="state.accounts.length" class="account-sync-list">
              <article
                v-for="account in state.accounts"
                :key="account.id"
                class="account-sync-row"
                :class="`account-sync-row--${syncTone(account)}`"
              >
                <header class="account-sync-row__header">
                  <span class="account-sync-row__avatar" :style="{ background: account.accent }">
                    {{ account.name.slice(0, 1).toUpperCase() }}
                  </span>
                  <div class="account-sync-row__identity">
                    <div>
                      <h3>{{ account.name }}</h3>
                      <span class="account-provider">{{ account.provider === "imap" ? "IMAP / SMTP" : "本地工作区" }}</span>
                    </div>
                    <p>{{ account.email }}</p>
                  </div>
                  <span class="sync-status" :class="`sync-status--${syncTone(account)}`">
                    <LoaderCircle
                      v-if="syncTone(account) === 'busy'"
                      :size="13"
                      class="spinning"
                    />
                    <CheckCircle2 v-else-if="syncTone(account) === 'ok' || syncTone(account) === 'local'" :size="13" />
                    <CircleAlert v-else :size="13" />
                    {{ syncLabel(account) }}
                  </span>
                  <div v-if="account.provider === 'imap'" class="account-sync-row__actions">
                    <button
                      v-if="connectionFor(account)?.enabled"
                      class="button button--quiet button--compact"
                      type="button"
                      :disabled="syncingAccountId === account.id || connectionFor(account)?.syncState === 'syncing'"
                      @click="requestSync(account)"
                    >
                      <LoaderCircle v-if="syncingAccountId === account.id" :size="14" class="spinning" />
                      <RefreshCw v-else :size="14" /> 立即同步
                    </button>
                    <button class="button button--soft button--compact" type="button" @click="openAccountManager(account)">
                      <RotateCcw v-if="connectionFor(account)?.enabled === false" :size="14" />
                      <ServerCog v-else :size="14" />
                      {{ connectionFor(account)?.enabled === false ? "重新连接" : "编辑连接" }}
                    </button>
                    <button
                      v-if="connectionFor(account)?.enabled"
                      class="button button--danger-quiet button--compact"
                      type="button"
                      @click="confirmDisconnectId = account.id"
                    >
                      <Unplug :size="14" /> 断开
                    </button>
                  </div>
                </header>

                <div v-if="connectionFor(account)" class="account-connection-grid">
                  <div>
                    <span>收信服务器</span>
                    <code>{{ connectionFor(account)?.imapHost }}:{{ connectionFor(account)?.imapPort }}</code>
                    <small>{{ securityLabel(connectionFor(account)?.imapSecurity || "") }} · {{ connectionFor(account)?.imapUsername }}</small>
                  </div>
                  <div>
                    <span>发信服务器</span>
                    <code>{{ connectionFor(account)?.smtpHost }}:{{ connectionFor(account)?.smtpPort }}</code>
                    <small>{{ securityLabel(connectionFor(account)?.smtpSecurity || "") }} · {{ connectionFor(account)?.smtpUsername }}</small>
                  </div>
                  <div>
                    <span>同步节奏</span>
                    <strong>
                      {{ connectionFor(account)?.lastSyncAt ? `${relativeTime(connectionFor(account)?.lastSyncAt || "")}前完成` : "尚未完成首次同步" }}
                    </strong>
                    <small v-if="connectionFor(account)?.enabled">
                      {{ connectionFor(account)?.nextSyncAt ? `下次自动同步 ${relativeTime(connectionFor(account)?.nextSyncAt || "")}后` : "后台每 3 分钟检查新邮件" }}
                    </small>
                    <small v-else>密码已清除，重新连接后才能同步和发信</small>
                  </div>
                </div>

                <div v-if="connectionFor(account)?.lastSyncError" class="account-sync-error" role="alert">
                  <CircleAlert :size="16" />
                  <div><strong>最近一次同步未完成</strong><p>{{ connectionFor(account)?.lastSyncError }}</p></div>
                </div>

                <p v-if="account.provider !== 'imap'" class="local-account-note">
                  <HardDrive :size="15" /> 本地账户的邮件、日历、联系人与任务仅保存在当前设备。
                </p>

                <div v-if="confirmDisconnectId === account.id" class="disconnect-confirm" role="alert">
                  <span><Unplug :size="16" /></span>
                  <div>
                    <strong>断开 {{ account.name }}？</strong>
                    <p>服务器端邮件不会被删除；本机会立即清除已保存的邮箱密码，并停止同步与发送。</p>
                  </div>
                  <button class="button button--ghost button--compact" type="button" @click="confirmDisconnectId = ''">取消</button>
                  <button
                    class="button button--danger-solid button--compact"
                    type="button"
                    :disabled="disconnectingAccountId === account.id"
                    @click="confirmDisconnect(account)"
                  >
                    <LoaderCircle v-if="disconnectingAccountId === account.id" :size="14" class="spinning" />
                    <Unplug v-else :size="14" /> 确认断开
                  </button>
                </div>
              </article>
            </div>

            <div v-else class="module-empty module-empty--bordered">
              <Mail :size="28" /><h3>还没有邮箱账户</h3>
              <p>使用标准 IMAP 与 SMTP 连接你的邮箱，或创建一个离线本地工作区。</p>
              <button class="button button--primary" type="button" @click="emit('connect')"><Plus :size="16" /> 连接第一个邮箱</button>
            </div>

            <div class="section-heading section-heading--list">
              <div>
                <h3>发送队列与最近发送</h3>
                <p>失败邮件只在确认尚未发送时允许重试；状态待确认的邮件必须先检查服务器“已发送”。</p>
              </div>
            </div>
            <div v-if="state.outbox.length" class="outbox-list">
              <article v-for="item in state.outbox.slice(0, 8)" :key="item.id" class="outbox-row">
                <span class="outbox-row__icon" :class="`outbox-row__icon--${outboxTone(item.status)}`">
                  <LoaderCircle v-if="outboxTone(item.status) === 'busy'" :size="17" class="spinning" />
                  <CircleAlert v-else-if="outboxTone(item.status) === 'error'" :size="17" />
                  <Send v-else :size="17" />
                </span>
                <div class="outbox-row__main">
                  <div>
                    <strong>{{ item.subject || "（无主题）" }}</strong>
                    <span class="outbox-status" :class="`outbox-status--${outboxTone(item.status)}`">
                      {{ outboxStatusLabel(item.status) }}
                    </span>
                  </div>
                  <p>
                    至 {{ item.to.map((participant) => participant.name || participant.address).join("、") || "未填写收件人" }}
                    · {{ accountByID.get(item.accountId)?.name || "未知账户" }}
                  </p>
                  <small>
                    {{ relativeTime(item.updatedAt || item.createdAt) }}前更新
                    <template v-if="item.attempts"> · 已尝试 {{ item.attempts }} 次</template>
                    <template v-if="item.attachments?.length"> · {{ item.attachments.length }} 个附件</template>
                  </small>
                  <p v-if="item.error" class="outbox-row__error">{{ item.error }}</p>
                  <p v-if="item.status === 'unknown'" class="outbox-row__unknown">
                    服务器可能已经接收这封邮件。请先检查“已发送”，不要直接重复发送。
                  </p>
                </div>
                <button
                  v-if="canRetryOutbox(item)"
                  class="button button--soft button--compact"
                  type="button"
                  :disabled="retryingOutboxId === item.id"
                  @click="retryOutbox(item)"
                >
                  <LoaderCircle v-if="retryingOutboxId === item.id" :size="14" class="spinning" />
                  <RotateCcw v-else :size="14" /> 重试
                </button>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <History :size="26" /><h3>发送队列为空</h3>
              <p>写信发送后，等待、失败和状态待确认的邮件会留在这里。</p>
            </div>
          </div>

          <div v-else-if="section === 'access'" key="access" class="settings-panel">
            <section class="settings-intro settings-intro--security">
              <div><p class="eyebrow">MODEL CONTEXT PROTOCOL</p><h2>让 AI 帮忙，边界由你决定。</h2><p>每个连接拥有独立权限、账户范围和可撤销密钥。内容在邮件中被视为不可信数据，不能替代你的授权。</p></div>
              <div class="security-orbit" aria-hidden="true"><span><ShieldCheck :size="25" /></span><i></i><i></i><i></i></div>
            </section>

            <div class="section-heading">
              <div><h3>三档权限</h3><p>权限逐级增加，默认从“基础”开始。</p></div>
              <button class="button button--primary button--compact" type="button" @click="grantDialog = true"><Plus :size="16" /> 创建 MCP 连接</button>
            </div>
            <div class="permission-showcase">
              <article class="permission-card permission-card--basic">
                <span class="permission-card__icon"><Eye :size="21" /></span><div><p>01 · READ ONLY</p><h3>基础</h3><strong>最近一月，只读</strong></div>
                <ul><li><Check :size="14" /> 读取最近 30 天邮件内容</li><li><Check :size="14" /> 搜索、计数和附件清单遵循同一边界</li><li><span></span> 不能创建、修改或发送</li></ul>
              </article>
              <article class="permission-card permission-card--advanced">
                <span class="permission-card__icon"><WandSparkles :size="21" /></span><div><p>02 · ADDITIVE</p><h3>进阶</h3><strong>只读 + 添加新记录</strong></div>
                <ul><li><Check :size="14" /> 包含基础档全部能力</li><li><Check :size="14" /> 新增未发送草稿、日程、联系人、任务</li><li><span></span> 不能发送或改动已有内容</li></ul>
              </article>
              <article class="permission-card permission-card--complete">
                <span class="permission-card__icon"><ShieldAlert :size="21" /></span><div><p>03 · FULL CONTROL</p><h3>完全</h3><strong>全部数据 + 管理操作</strong></div>
                <ul><li><Check :size="14" /> 不受 30 天边界限制</li><li><Check :size="14" /> 发送、编辑、删除、邀请参与者</li><li><LockKeyhole :size="13" /> 高风险动作仍需桌面确认</li></ul>
              </article>
            </div>

            <div class="section-heading section-heading--list">
              <div><h3>已授权连接</h3><p>{{ activeGrants.length }} 个活跃连接</p></div>
            </div>
            <div v-if="activeGrants.length" class="grant-list">
              <article v-for="grant in activeGrants" :key="grant.id" class="grant-row">
                <span class="grant-row__icon" :class="`grant-row__icon--${grant.tier.toLowerCase()}`"><KeyRound :size="18" /></span>
                <div class="grant-row__main">
                  <div><strong>{{ grant.name }}</strong><span class="tier-badge" :class="`tier-badge--${grant.tier.toLowerCase()}`">{{ tierLabel(grant.tier) }}</span></div>
                  <p>{{ grant.client }} · 密钥 {{ grant.tokenPrefix }}… · {{ grant.lastUsedAt ? `上次使用 ${relativeTime(grant.lastUsedAt)}前` : "尚未使用" }}</p>
                  <div class="grant-scope-pills">
                    <span v-for="accountId in grant.accountIds" :key="accountId"><i :style="{ background: accountByID.get(accountId)?.accent }"></i>{{ accountByID.get(accountId)?.name || accountId }}</span>
                    <span v-if="!grant.accountIds.length">无账户范围</span>
                    <span v-if="grant.backupChoice === 'created'" class="grant-backup-pill"><DatabaseBackup :size="12" /> 启用前已备份</span>
                  </div>
                </div>
                <button class="button button--danger-quiet button--compact" type="button" @click="revokeGrant(grant)">立即撤销</button>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <KeyRound :size="27" /><h3>还没有 MCP 连接</h3><p>只在需要时创建一个连接，并为它选择最小够用的权限。</p>
              <button class="button button--soft" type="button" @click="grantDialog = true"><Plus :size="16" /> 创建第一个连接</button>
            </div>
            <div class="inline-notice inline-notice--soft"><ServerCog :size="18" /><p>OpenMailX 同时提供本地 stdio 传输与 Streamable HTTP 端点。远程 HTTP 只监听回环地址，每次请求都会重新校验权限档位。</p></div>
          </div>

          <div v-else-if="section === 'rest'" key="rest" class="settings-panel">
            <section class="settings-intro">
              <div><p class="eyebrow">VERSIONED LOCAL API</p><h2>你的数据，也有清晰的接口。</h2><p>完整的资源化 REST API、统一错误结构与 SSE 事件流，所有写操作在本地完成权限检查。</p></div>
              <span class="api-version">v1</span>
            </section>
            <div class="api-base-card">
              <div><span>LOCAL BASE URL</span><code>{{ baseUrl }}/api/v1</code></div>
              <button class="button button--soft button--compact" type="button" @click="copyEndpoint('/api/v1')">复制地址</button>
              <a class="button button--quiet button--compact" :href="`${baseUrl}/openapi.yaml`" target="_blank" rel="noreferrer"><FileKey2 :size="15" /> OpenAPI 文档</a>
            </div>
            <div class="section-heading section-heading--list"><div><h3>API 令牌</h3><p>为脚本和自动化创建最小权限令牌；令牌只显示一次。</p></div><button class="button button--primary button--compact" type="button" @click="tokenDialog = true"><Plus :size="16" /> 生成令牌</button></div>
            <div v-if="state.apiTokens.filter((item) => item.status === 'active').length" class="token-list">
              <article v-for="token in state.apiTokens.filter((item) => item.status === 'active')" :key="token.id" class="token-row">
                <span><KeyRound :size="17" /></span><div><strong>{{ token.name }}</strong><p><code>{{ token.prefix }}…</code> · {{ token.scopes.length }} 项权限 · {{ token.lastUsedAt ? `${relativeTime(token.lastUsedAt)}前使用` : "尚未使用" }}</p></div>
                <button class="icon-button icon-button--danger" type="button" aria-label="撤销令牌" @click="revokeToken(token.id)"><Trash2 :size="16" /></button>
              </article>
            </div>
            <div v-else class="token-empty"><KeyRound :size="22" /><p>尚未创建自动化令牌</p></div>
            <div class="section-heading section-heading--list"><div><h3>API 资源</h3><p>列表使用游标分页，错误使用同一结构。</p></div></div>
            <div class="endpoint-table">
              <button v-for="[method, path, description] in endpoints" :key="path + method" type="button" @click="copyEndpoint(path.replace(/\{.*?\}/g, 'id'))">
                <span class="method-badge">{{ method }}</span><code>{{ path }}</code><span>{{ description }}</span><ChevronRight :size="15" />
              </button>
            </div>
            <div class="api-contract-grid">
              <article><span>01</span><h3>游标分页</h3><p>会话列表返回 <code>nextCursor</code>，避免页码在实时收件箱中漂移。</p></article>
              <article><span>02</span><h3>幂等写入</h3><p>发送接口强制要求 <code>Idempotency-Key</code>；同键不同内容返回冲突。</p></article>
              <article><span>03</span><h3>统一错误</h3><p><code>error.code</code>、<code>message</code>、<code>details</code> 与请求 ID 始终一致。</p></article>
            </div>
          </div>

          <div v-else-if="section === 'backups'" key="backups" class="settings-panel">
            <section class="settings-intro settings-intro--backup">
              <div><p class="eyebrow">ENCRYPTED SNAPSHOTS</p><h2>随时留一份，安静的退路。</h2><p>备份通过 SQLite 在线备份 API 获取一致快照，并保留 SQLCipher 页级加密。创建后立即进行完整性校验。</p></div>
              <button class="button button--primary" type="button" :disabled="creatingBackup" @click="createBackup"><DatabaseBackup :size="17" /> {{ creatingBackup ? "正在创建并校验…" : "创建加密备份" }}</button>
            </section>
            <div v-if="!state.backups.length" class="backup-warning">
              <span><CircleAlert :size="20" /></span><div><strong>还没有可用备份</strong><p>在启用 COMPLETE MCP 权限之前，建议先建立一份可校验快照。备份文件与当前工作区密钥绑定，只保存在本机。</p></div>
            </div>
            <div v-if="state.backups.length" class="backup-grid">
              <article v-for="backup in state.backups" :key="backup.filename" class="backup-card">
                <header><span class="backup-card__icon"><DatabaseBackup :size="21" /></span><span class="verified-badge"><CheckCircle2 :size="13" /> 已校验</span></header>
                <h3>{{ backup.filename }}</h3>
                <p>{{ new Date(backup.createdAt).toLocaleString("zh-CN") }}</p>
                <dl><div><dt>大小</dt><dd>{{ fileSize(backup.size) }}</dd></div><div><dt>加密</dt><dd>SQLCipher</dd></div></dl>
                <code>SHA-256 {{ backup.checksum.slice(0, 16) }}…</code>
                <footer>
                  <button class="button button--ghost button--compact" type="button" :disabled="verifyingBackup === backup.filename" @click="verifyBackup(backup)"><RefreshCw :size="14" :class="{ spinning: verifyingBackup === backup.filename }" /> 校验</button>
                  <button class="button button--soft button--compact" type="button" @click="downloadBackup(backup)"><Download :size="14" /> 下载</button>
                </footer>
              </article>
            </div>
            <div class="backup-facts">
              <article><LockKeyhole :size="19" /><div><strong>与工作区密钥绑定</strong><p>导出的文件无法在另一份工作区密钥下打开；迁移时请同时安全迁移密钥。</p></div></article>
              <article><ArchiveRestore :size="19" /><div><strong>在线一致快照</strong><p>使用 SQLCipher 在线备份 API，在正常使用期间也能获得一致数据库副本。</p></div></article>
              <article><ShieldCheck :size="19" /><div><strong>自动完整性校验</strong><p>每次创建后使用 SQLCipher 的 cipher_integrity_check 验证，不只检查文件是否存在。</p></div></article>
            </div>
          </div>

          <div v-else-if="section === 'approvals'" key="approvals" class="settings-panel">
            <section class="settings-intro settings-intro--approval">
              <div><p class="eyebrow">HUMAN IN THE LOOP</p><h2>关键一步，始终由你按下。</h2><p>COMPLETE 连接发送邮件等开放世界操作时，会在这里等待确认。请求 15 分钟后自动失效，拒绝后不会执行。</p></div>
              <span class="approval-count"><strong>{{ pendingApprovals.length }}</strong><small>等待处理</small></span>
            </section>
            <div v-if="pendingApprovals.length" class="approval-list">
              <article v-for="approval in pendingApprovals" :key="approval.id" class="approval-card">
                <header><span><BellRing :size="19" /></span><div><p>{{ approval.requester }} · {{ relativeTime(approval.requestedAt) }}前</p><h3>{{ approval.title }}</h3></div></header>
                <p>{{ approval.description }}</p>
                <footer>
                  <span>有效期至 {{ new Date(approval.expiresAt).toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit" }) }}</span>
                  <div><button class="button button--ghost button--compact" type="button" @click="decideApproval(approval, false)">拒绝</button><button class="button button--primary button--compact" type="button" @click="decideApproval(approval, true)"><Check :size="15" /> 允许这次操作</button></div>
                </footer>
              </article>
            </div>
            <div v-else class="module-empty module-empty--bordered">
              <ShieldCheck :size="28" /><h3>没有等待确认的操作</h3><p>高风险 MCP 请求会出现在这里，不会在后台悄悄执行。</p>
            </div>
            <div class="section-heading section-heading--list"><div><h3>最近决定</h3><p>审批结果会写入本机活动记录。</p></div></div>
            <div class="approval-history">
              <article v-for="approval in state.approvals.filter((item) => item.status !== 'pending').slice(0, 8)" :key="approval.id">
                <span :class="`decision-icon decision-icon--${approval.status}`"><CheckCircle2 v-if="approval.status === 'approved' || approval.status === 'consumed'" :size="16" /><CircleAlert v-else :size="16" /></span>
                <div><strong>{{ approval.title }}</strong><p>{{ approval.requester }} · {{ approval.status === "approved" ? "已批准" : approval.status === "consumed" ? "已执行" : approval.status === "denied" ? "已拒绝" : "已过期" }}</p></div>
                <time>{{ relativeTime(approval.decidedAt || approval.requestedAt) }}前</time>
              </article>
            </div>
          </div>

          <div v-else-if="section === 'audit'" key="audit" class="settings-panel">
            <section class="settings-intro">
              <div><p class="eyebrow">LOCAL AUDIT TRAIL</p><h2>谁做了什么，一眼看清。</h2><p>授权、发送、修改和备份操作会连同调用者、结果与请求时间记录在加密数据库中。</p></div>
              <span class="audit-lock"><LockKeyhole :size="16" /> 本机保存</span>
            </section>
            <div class="audit-list">
              <article v-for="event in state.audit" :key="event.id" class="audit-row">
                <span class="audit-row__dot"><Activity :size="15" /></span>
                <div><strong>{{ actionLabel[event.action] || event.action }}</strong><p>{{ event.actor }} · <code>{{ event.targetType }}/{{ event.targetId.slice(0, 14) }}</code></p></div>
                <span class="audit-outcome" :class="{ 'is-failed': event.outcome !== 'succeeded' }">{{ event.outcome === "succeeded" ? "成功" : event.outcome }}</span>
                <time>{{ relativeTime(event.createdAt) }}前</time>
              </article>
              <div v-if="!state.audit.length" class="module-empty"><Activity :size="28" /><h3>暂无活动记录</h3><p>开始使用工作区后，操作会出现在这里。</p></div>
            </div>
          </div>

          <div v-else key="appearance" class="settings-panel">
            <section class="settings-intro">
              <div><p class="eyebrow">APPEARANCE & ACCESS</p><h2>让界面适应你，也适应你的设备。</h2><p>所有外观选择只保存在本机。系统级减少动态、减少透明和高对比偏好始终会被尊重。</p></div>
              <Palette :size="36" />
            </section>
            <div class="appearance-section">
              <h3>外观模式</h3>
              <div class="theme-grid">
                <button v-for="option in [{ id: 'light', label: '浅色', note: '日光般清晰', icon: Sun }, { id: 'dark', label: '深色', note: '低光下专注', icon: Moon }, { id: 'system', label: '跟随系统', note: '自动切换', icon: MonitorCog }]" :key="option.id" type="button" :class="{ active: theme === option.id }" @click="theme = option.id as ThemeMode">
                  <span class="theme-preview" :class="`theme-preview--${option.id}`"><i></i><b></b><em></em></span>
                  <span><component :is="option.icon" :size="17" /><strong>{{ option.label }}</strong><small>{{ option.note }}</small></span>
                  <CheckCircle2 v-if="theme === option.id" :size="18" />
                </button>
              </div>
            </div>
            <div class="appearance-section">
              <h3>动效与可读性</h3>
              <div class="setting-toggles">
                <label><span class="toggle-icon"><WandSparkles :size="18" /></span><span><strong>减少动态效果</strong><small>保留状态提示，去掉位移、弹性和惯性动画。</small></span><input v-model="reducedMotion" type="checkbox" /><i></i></label>
                <label><span class="toggle-icon"><CloudCog :size="18" /></span><span><strong>减少透明材质</strong><small>将侧栏、工具栏和浮层改为高不透明度实色。</small></span><input v-model="reducedTransparency" type="checkbox" /><i></i></label>
                <label><span class="toggle-icon"><Contrast :size="18" /></span><span><strong>增强对比度</strong><small>强化文字、边框与交互焦点，适合复杂显示器。</small></span><input v-model="highContrast" type="checkbox" /><i></i></label>
              </div>
            </div>
            <div class="appearance-section">
              <h3>语言</h3>
              <div class="language-picker"><button type="button" :class="{ active: locale === 'zh' }" @click="changeLocale('zh')"><Languages :size="17" /><span><strong>简体中文</strong><small>Chinese (Simplified)</small></span><Check v-if="locale === 'zh'" :size="16" /></button><button type="button" :class="{ active: locale === 'en' }" @click="changeLocale('en')"><Globe2 :size="17" /><span><strong>English</strong><small>English（基础界面）</small></span><Check v-if="locale === 'en'" :size="16" /></button></div>
            </div>
          </div>
        </Transition>
      </main>
    </div>

    <GrantDialog v-if="grantDialog" @close="grantDialog = false" />
    <TokenDialog v-if="tokenDialog" @close="tokenDialog = false" />
  </div>
</template>
