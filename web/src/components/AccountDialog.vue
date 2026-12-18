<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import {
  Check,
  CheckCircle2,
  CircleAlert,
  CloudCog,
  ExternalLink,
  Eye,
  EyeOff,
  HardDrive,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  Mail,
  Server,
  ShieldCheck,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import { api, ApiError, openExternalURL } from "../api";
import { addToast, createLocalWorkspace, errorMessage, loadWorkspace, state } from "../workspace";
import type {
  Account,
  AccountConnection,
  IMAPConnectionInput,
  MailOAuthProvider,
  MailOAuthStart,
  MailOAuthStatus,
} from "../types";

type Security = "tls" | "starttls";
type ProgressStage = "idle" | "verify" | "commit" | "sync" | "done";
type MailProviderID = "gmail" | "microsoft" | "imap" | "local";
type OAuthProviderID = "gmail" | "microsoft";
type ActiveOAuthFlow = MailOAuthStart & { browserOpened: boolean };

const props = defineProps<{ account?: Account | null }>();
const emit = defineEmits<{ close: [] }>();

const providers = [
  {
    id: "gmail" as const,
    label: "Gmail",
    note: "OAuth 2.0 · Google Workspace 与个人 Gmail",
    icon: Mail,
  },
  {
    id: "microsoft" as const,
    label: "Microsoft 365 / Outlook",
    note: "OAuth 2.0 · 工作账户与 Outlook.com",
    icon: CloudCog,
  },
  {
    id: "imap" as const,
    label: "IMAP / SMTP 邮箱",
    note: "应用专用密码 · iCloud、Fastmail、QQ 等",
    icon: Server,
  },
  {
    id: "local" as const,
    label: "本地工作区",
    note: "完全离线，不连接外部邮件服务器",
    icon: HardDrive,
  },
];

const presets = [
  {
    id: "custom",
    label: "自定义服务器",
    imapHost: "",
    imapPort: 993,
    imapSecurity: "tls" as Security,
    smtpHost: "",
    smtpPort: 465,
    smtpSecurity: "tls" as Security,
  },
  {
    id: "icloud",
    label: "iCloud Mail",
    imapHost: "imap.mail.me.com",
    imapPort: 993,
    imapSecurity: "tls" as Security,
    smtpHost: "smtp.mail.me.com",
    smtpPort: 587,
    smtpSecurity: "starttls" as Security,
  },
  {
    id: "fastmail",
    label: "Fastmail",
    imapHost: "imap.fastmail.com",
    imapPort: 993,
    imapSecurity: "tls" as Security,
    smtpHost: "smtp.fastmail.com",
    smtpPort: 465,
    smtpSecurity: "tls" as Security,
  },
  {
    id: "qq",
    label: "QQ / Foxmail",
    imapHost: "imap.qq.com",
    imapPort: 993,
    imapSecurity: "tls" as Security,
    smtpHost: "smtp.qq.com",
    smtpPort: 465,
    smtpSecurity: "tls" as Security,
  },
  {
    id: "netease163",
    label: "网易 163 邮箱",
    imapHost: "imap.163.com",
    imapPort: 993,
    imapSecurity: "tls" as Security,
    smtpHost: "smtp.163.com",
    smtpPort: 465,
    smtpSecurity: "tls" as Security,
  },
  {
    id: "netease126",
    label: "网易 126 邮箱",
    imapHost: "imap.126.com",
    imapPort: 993,
    imapSecurity: "tls" as Security,
    smtpHost: "smtp.126.com",
    smtpPort: 465,
    smtpSecurity: "tls" as Security,
  },
  {
    id: "tencent-exmail",
    label: "腾讯企业邮",
    imapHost: "imap.exmail.qq.com",
    imapPort: 993,
    imapSecurity: "tls" as Security,
    smtpHost: "smtp.exmail.qq.com",
    smtpPort: 465,
    smtpSecurity: "tls" as Security,
  },
  {
    id: "yahoo",
    label: "Yahoo Mail",
    imapHost: "imap.mail.yahoo.com",
    imapPort: 993,
    imapSecurity: "tls" as Security,
    smtpHost: "smtp.mail.yahoo.com",
    smtpPort: 465,
    smtpSecurity: "tls" as Security,
  },
];

const editingAccount = computed(() => {
  const provider = props.account?.provider;
  if (provider !== "imap" && provider !== "gmail" && provider !== "microsoft") return null;
  return props.account ?? null;
});
const existingConnection = computed(() =>
  editingAccount.value
    ? state.connections.find((connection) => connection.accountId === editingAccount.value?.id)
    : undefined,
);
const isEditing = computed(() => Boolean(editingAccount.value));
const isLocal = computed(() => form.provider === "local" && !isEditing.value);
const isOAuthProvider = computed(() => form.provider === "gmail" || form.provider === "microsoft");
const isIMAPProvider = computed(() => form.provider === "imap");
const needsPassword = computed(() => !isEditing.value || !existingConnection.value?.enabled);
const wasDisconnected = Boolean(existingConnection.value && !existingConnection.value.enabled);

const form = reactive({
  provider: initialProvider(editingAccount.value) as MailProviderID,
  name: editingAccount.value?.name ?? "",
  email: editingAccount.value?.email ?? "",
  accent: editingAccount.value?.accent ?? "#2563d9",
  preset: detectPreset(existingConnection.value),
  imapHost: existingConnection.value?.imapHost ?? "",
  imapPort: existingConnection.value?.imapPort ?? 993,
  imapSecurity: (existingConnection.value?.imapSecurity ?? "tls") as Security,
  imapUsername: existingConnection.value?.imapUsername ?? "",
  imapPassword: "",
  smtpHost: existingConnection.value?.smtpHost ?? "",
  smtpPort: existingConnection.value?.smtpPort ?? 465,
  smtpSecurity: (existingConnection.value?.smtpSecurity ?? "tls") as Security,
  smtpUsername: existingConnection.value?.smtpUsername ?? "",
  smtpPassword: "",
});

const fieldError = ref("");
const showSecrets = ref(false);
const stage = ref<ProgressStage>("idle");
const submitted = ref(false);
const oauthProviders = ref<MailOAuthProvider[]>([]);
const oauthProvidersLoading = ref(true);
const oauthProvidersError = ref("");
const oauthStarting = ref(false);
const oauthCancelling = ref(false);
const oauthFlow = ref<ActiveOAuthFlow | null>(null);
let oauthPollTimer: number | undefined;

const selectedOAuthProvider = computed(() =>
  oauthProviders.value.find((provider) => provider.id === form.provider),
);
const oauthUnavailable = computed(
  () =>
    isOAuthProvider.value &&
    (oauthProvidersLoading.value || !selectedOAuthProvider.value?.configured),
);
const oauthProviderName = computed(
  () => providers.find((provider) => provider.id === form.provider)?.label ?? "邮箱",
);
const working = computed(
  () =>
    oauthStarting.value ||
    Boolean(oauthFlow.value) ||
    stage.value === "verify" ||
    stage.value === "commit" ||
    stage.value === "sync",
);
const dialogTitle = computed(() => {
  if (!isEditing.value) return "连接邮箱账户";
  return isOAuthProvider.value ? `重新授权 ${oauthProviderName.value}` : "编辑邮箱连接";
});

const progressSteps = computed(() =>
  isEditing.value
    ? ["验证 IMAP 与 SMTP", "更新本地加密配置", "重新开始同步"]
    : ["验证 IMAP 与 SMTP", "创建本地账户", "同步最近 30 天"],
);
const stageNumber = computed(() => {
  const values: Record<ProgressStage, number> = { idle: -1, verify: 0, commit: 1, sync: 2, done: 3 };
  return values[stage.value];
});
const submitLabel = computed(() => {
  if (oauthStarting.value) return "正在创建授权请求…";
  if (oauthFlow.value) return "等待浏览器授权…";
  if (isOAuthProvider.value) {
    return isEditing.value ? `重新授权 ${oauthProviderName.value}` : `使用 ${oauthProviderName.value} 登录`;
  }
  if (stage.value === "verify") return "正在验证服务器…";
  if (stage.value === "commit" || stage.value === "sync") return "正在保存连接…";
  if (isLocal.value) return "创建本地账户";
  if (existingConnection.value && !existingConnection.value.enabled) return "重新连接并同步";
  return isEditing.value ? "保存连接更改" : "验证并连接邮箱";
});

function initialProvider(account: Account | null): MailProviderID {
  switch (account?.provider) {
    case "gmail":
      return "gmail";
    case "microsoft":
      return "microsoft";
    case "imap":
      return "imap";
    default:
      return "imap";
  }
}

function detectPreset(connection?: AccountConnection): string {
  if (!connection) return "custom";
  const preset = presets.find(
    (item) =>
      item.imapHost === connection.imapHost &&
      item.smtpHost === connection.smtpHost &&
      item.imapPort === connection.imapPort &&
      item.smtpPort === connection.smtpPort,
  );
  return preset?.id ?? "custom";
}

function providerNote(provider: (typeof providers)[number]): string {
  if (provider.id !== "gmail" && provider.id !== "microsoft") return provider.note;
  if (oauthProvidersLoading.value) return `${provider.note} · 正在检查配置`;
  const status = oauthProviders.value.find((item) => item.id === provider.id);
  if (status?.configured) return `${provider.note} · 已配置`;
  if (oauthProvidersError.value) return `${provider.note} · 配置状态不可用`;
  return `${provider.note} · 需完成 OAuth 配置`;
}

function applyPreset(): void {
  const preset = presets.find((item) => item.id === form.preset);
  if (!preset || preset.id === "custom") return;
  form.imapHost = preset.imapHost;
  form.imapPort = preset.imapPort;
  form.imapSecurity = preset.imapSecurity;
  form.smtpHost = preset.smtpHost;
  form.smtpPort = preset.smtpPort;
  form.smtpSecurity = preset.smtpSecurity;
}

watch(
  () => form.email,
  (email, previousEmail) => {
    const address = email.trim();
    if (!form.imapUsername.trim() || form.imapUsername === previousEmail) form.imapUsername = address;
    if (!form.smtpUsername.trim() || form.smtpUsername === previousEmail) form.smtpUsername = address;
  },
);

watch(
  () => form.provider,
  () => {
    fieldError.value = "";
  },
);

onMounted(() => {
  void loadOAuthProviders();
});

onBeforeUnmount(() => {
  stopOAuthPolling();
  const activeFlow = oauthFlow.value;
  if (activeFlow) {
    void api
      .delete(`/api/v1/accounts/oauth/flows/${encodeURIComponent(activeFlow.flowId)}`)
      .catch(() => undefined);
  }
});

async function loadOAuthProviders(): Promise<void> {
  oauthProvidersLoading.value = true;
  oauthProvidersError.value = "";
  try {
    const response = await api.get<{ items: MailOAuthProvider[] }>("/api/v1/accounts/oauth/providers");
    oauthProviders.value = response.items;
  } catch (error) {
    oauthProvidersError.value = errorMessage(error);
  } finally {
    oauthProvidersLoading.value = false;
  }
}

function validEmail(address: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(address);
}

function validPort(port: number): boolean {
  return Number.isInteger(port) && port >= 1 && port <= 65535;
}

function validate(): boolean {
  fieldError.value = "";
  if (!form.name.trim() || form.name.trim().length > 120) {
    fieldError.value = "请填写不超过 120 个字符的账户名称。";
    return false;
  }
  if (!validEmail(form.email.trim())) {
    fieldError.value = "请填写有效的邮箱地址。";
    return false;
  }
  if (isLocal.value || isOAuthProvider.value) return true;
  if (!form.imapHost.trim() || !form.smtpHost.trim()) {
    fieldError.value = "请填写 IMAP 和 SMTP 服务器地址。";
    return false;
  }
  if (!validPort(form.imapPort) || !validPort(form.smtpPort)) {
    fieldError.value = "端口必须是 1 到 65535 之间的整数。";
    return false;
  }
  if (!form.imapUsername.trim() || !form.smtpUsername.trim()) {
    fieldError.value = "请填写 IMAP 和 SMTP 用户名。";
    return false;
  }
  if (needsPassword.value && (!form.imapPassword.trim() || !form.smtpPassword.trim())) {
    fieldError.value = "首次连接或重新连接时，请填写 IMAP 与 SMTP 密码或应用专用密码。";
    return false;
  }
  return true;
}

function connectionPayload(): IMAPConnectionInput {
  return {
    name: form.name.trim(),
    email: form.email.trim(),
    accent: form.accent,
    imapHost: form.imapHost.trim(),
    imapPort: Number(form.imapPort),
    imapSecurity: form.imapSecurity,
    imapUsername: form.imapUsername.trim(),
    ...(form.imapPassword ? { imapPassword: form.imapPassword } : {}),
    smtpHost: form.smtpHost.trim(),
    smtpPort: Number(form.smtpPort),
    smtpSecurity: form.smtpSecurity,
    smtpUsername: form.smtpUsername.trim(),
    ...(form.smtpPassword ? { smtpPassword: form.smtpPassword } : {}),
  };
}

function oauthErrorCodeMessage(code?: string): string {
  switch (code) {
    case "OAUTH_DENIED":
      return "授权在邮箱服务商页面被取消，可以重新开始。";
    case "OAUTH_STATE_INVALID":
      return "授权请求已过期或已失效，请重新开始。";
    case "OAUTH_ACCOUNT_MISMATCH":
      return "登录的邮箱与现有账户不一致，请选择原邮箱后重试。";
    case "OAUTH_NOT_CONFIGURED":
      return "此邮箱的 OAuth 应用尚未配置。请管理员完成 OAuth 配置并重启 OpenMailX。";
    case "MAIL_CONNECTION_FAILED":
      return "授权已完成，但 IMAP 或 SMTP 登录未通过。请确认服务商已允许邮件客户端访问后重试。";
    case "OAUTH_EXCHANGE_FAILED":
      return "邮箱服务商未完成授权交换，请稍后重新开始。";
    default:
      return "邮箱授权未完成，请重新开始。";
  }
}

function fieldMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.code === "MAIL_CONNECTION_FAILED") {
      const field = (error.details as { field?: string } | undefined)?.field;
      if (field === "imap") return "IMAP 验证未通过。请检查服务器、端口、加密方式和凭据。";
      if (field === "smtp") return "SMTP 验证未通过。请检查服务器、端口、加密方式和凭据。";
    }
    if (error.code === "OAUTH_NOT_CONFIGURED") {
      return oauthErrorCodeMessage(error.code);
    }
    if (error.code === "OAUTH_REAUTH_REQUIRED") {
      return "邮箱授权已失效，请重新授权后再继续。";
    }
    if (error.code === "OAUTH_REFRESH_FAILED") {
      return "邮箱服务商暂时无法刷新授权，请稍后重试。";
    }
    if (error.code === "OAUTH_ACCOUNT_MISMATCH") {
      return oauthErrorCodeMessage(error.code);
    }
  }
  return errorMessage(error);
}

function stopOAuthPolling(): void {
  if (oauthPollTimer !== undefined) {
    window.clearTimeout(oauthPollTimer);
    oauthPollTimer = undefined;
  }
}

function scheduleOAuthPoll(delay = 1500): void {
  stopOAuthPolling();
  if (!oauthFlow.value) return;
  oauthPollTimer = window.setTimeout(() => {
    oauthPollTimer = undefined;
    void pollOAuth();
  }, delay);
}

async function submitOAuth(): Promise<void> {
  if (!selectedOAuthProvider.value?.configured) {
    fieldError.value = oauthProvidersError.value || oauthErrorCodeMessage("OAUTH_NOT_CONFIGURED");
    return;
  }
  oauthStarting.value = true;
  fieldError.value = "";
  try {
    const provider = form.provider as OAuthProviderID;
    const path = editingAccount.value
      ? `/api/v1/accounts/${encodeURIComponent(editingAccount.value.id)}/connection/oauth/${provider}/start`
      : `/api/v1/accounts/oauth/${provider}/start`;
    const started = await api.post<MailOAuthStart>(path, {
      name: form.name.trim(),
      email: form.email.trim(),
      accent: form.accent,
    });
    const flow: ActiveOAuthFlow = { ...started, browserOpened: false };
    oauthFlow.value = flow;
    stage.value = "verify";
    const opened = await openExternalURL(started.authorizationUrl);
    if (oauthFlow.value?.flowId === started.flowId) {
      oauthFlow.value.browserOpened = opened;
      scheduleOAuthPoll();
    }
  } catch (error) {
    fieldError.value = fieldMessage(error);
  } finally {
    oauthStarting.value = false;
  }
}

async function pollOAuth(): Promise<void> {
  const activeFlow = oauthFlow.value;
  if (!activeFlow) return;
  if (Date.now() >= new Date(activeFlow.expiresAt).getTime()) {
    await failOAuth(activeFlow.flowId, oauthErrorCodeMessage("OAUTH_STATE_INVALID"));
    return;
  }
  try {
    const status = await api.get<MailOAuthStatus>(
      `/api/v1/accounts/oauth/flows/${encodeURIComponent(activeFlow.flowId)}`,
    );
    if (oauthFlow.value?.flowId !== activeFlow.flowId) return;
    if (status.status === "completed") {
      stopOAuthPolling();
      oauthFlow.value = null;
      stage.value = "commit";
      await loadWorkspace();
      await nextTick();
      stage.value = "sync";
      addToast(
        wasDisconnected
          ? "邮箱已重新授权，连接恢复并开始同步。"
          : isEditing.value
            ? "授权已更新，新的同步已经开始。"
            : "邮箱授权成功，令牌已加密保存并开始同步。",
        "success",
      );
      stage.value = "done";
      emit("close");
      return;
    }
    if (status.status === "failed") {
      await failOAuth(activeFlow.flowId, oauthErrorCodeMessage(status.errorCode));
      return;
    }
    if (fieldError.value === "暂时无法确认授权结果，正在重试。") fieldError.value = "";
    scheduleOAuthPoll();
  } catch (error) {
    if (oauthFlow.value?.flowId !== activeFlow.flowId) return;
    if (error instanceof ApiError && error.status === 404) {
      await failOAuth(activeFlow.flowId, oauthErrorCodeMessage("OAUTH_STATE_INVALID"));
      return;
    }
    fieldError.value = "暂时无法确认授权结果，正在重试。";
    scheduleOAuthPoll(3000);
  }
}

async function cleanupOAuthFlow(flowID: string): Promise<void> {
  await api.delete(`/api/v1/accounts/oauth/flows/${encodeURIComponent(flowID)}`).catch(() => undefined);
}

async function failOAuth(flowID: string, message: string): Promise<void> {
  stopOAuthPolling();
  oauthFlow.value = null;
  stage.value = "idle";
  submitted.value = false;
  fieldError.value = message;
  await cleanupOAuthFlow(flowID);
}

async function cancelOAuth(): Promise<void> {
  const activeFlow = oauthFlow.value;
  if (!activeFlow || oauthCancelling.value) return;
  oauthCancelling.value = true;
  stopOAuthPolling();
  oauthFlow.value = null;
  stage.value = "idle";
  submitted.value = false;
  fieldError.value = "";
  await cleanupOAuthFlow(activeFlow.flowId);
  oauthCancelling.value = false;
}

async function resumeOAuth(): Promise<void> {
  if (!oauthFlow.value) return;
  oauthFlow.value.browserOpened = await openExternalURL(oauthFlow.value.authorizationUrl);
}

async function closeDialog(): Promise<void> {
  if (oauthFlow.value) {
    await cancelOAuth();
    emit("close");
    return;
  }
  if (working.value) return;
  emit("close");
}

async function submit(): Promise<void> {
  if (working.value) return;
  submitted.value = true;
  if (!validate()) {
    submitted.value = false;
    return;
  }
  if (isLocal.value) {
    const account = await createLocalWorkspace(form.name.trim(), form.email.trim());
    if (account) emit("close");
    else submitted.value = false;
    return;
  }
  if (isOAuthProvider.value) {
    await submitOAuth();
    return;
  }

  stage.value = "verify";
  try {
    const payload = connectionPayload();
    if (editingAccount.value) {
      await api.patch<{ account: Account; connection: AccountConnection }>(
        `/api/v1/accounts/${encodeURIComponent(editingAccount.value.id)}/connection`,
        payload,
      );
    } else {
      await api.post<{ account: Account; connection: AccountConnection }>("/api/v1/accounts/imap", payload);
    }
    stage.value = "commit";
    await loadWorkspace();
    await nextTick();
    stage.value = "sync";
    addToast(
      wasDisconnected
        ? "邮箱已重新连接，凭据已加密保存并开始同步。"
        : isEditing.value
          ? "连接已更新，新的同步已经开始。"
          : "连接验证成功，账户已加密保存在本机。",
      "success",
    );
    stage.value = "done";
    emit("close");
  } catch (error) {
    stage.value = "idle";
    submitted.value = false;
    fieldError.value = fieldMessage(error);
  }
}
</script>

<template>
  <ModalShell
    :title="dialogTitle"
    eyebrow="LOCAL-FIRST MAIL"
    size="large"
    fixed-height
    @close="closeDialog"
  >
    <form class="stack-form account-form" novalidate @submit.prevent="submit">
      <div v-if="!isEditing" class="provider-grid" role="radiogroup" aria-label="邮箱类型">
        <button
          v-for="provider in providers"
          :key="provider.id"
          class="provider-option"
          :class="{ 'is-selected': form.provider === provider.id }"
          type="button"
          role="radio"
          :aria-checked="form.provider === provider.id"
          :disabled="working"
          @click="form.provider = provider.id"
        >
          <span class="provider-option__icon"><component :is="provider.icon" :size="21" /></span>
          <span class="provider-option__copy">
            <strong>{{ provider.label }}</strong>
            <small>{{ providerNote(provider) }}</small>
          </span>
          <span v-if="form.provider === provider.id" class="provider-option__check"><Check :size="14" /></span>
        </button>
      </div>

      <section class="account-form__section">
        <div class="account-form__section-head">
          <div>
            <p class="eyebrow">IDENTITY</p>
            <h3>账户身份</h3>
          </div>
          <span class="account-form__privacy"><LockKeyhole :size="13" /> 仅本机可见</span>
        </div>
        <div class="form-grid">
          <label class="field">
            <span>显示名称</span>
            <input v-model="form.name" autocomplete="name" placeholder="Aster Studio" autofocus />
          </label>
          <label class="field">
            <span>邮箱地址</span>
            <input
              v-model="form.email"
              type="email"
              autocomplete="email"
              placeholder="hello@example.com"
              :readonly="isEditing && isOAuthProvider"
            />
          </label>
        </div>
      </section>

      <template v-if="isOAuthProvider">
        <section class="oauth-connect-panel">
          <div class="oauth-connect-panel__intro">
            <span class="oauth-connect-panel__icon">
              <ShieldCheck :size="20" />
            </span>
            <div>
              <p class="eyebrow">OAUTH 2.0 + XOAUTH2</p>
              <h3>{{ isEditing ? `重新授权 ${oauthProviderName}` : `连接 ${oauthProviderName}` }}</h3>
              <p v-if="isEditing">
                浏览器会重新验证当前邮箱身份。OpenMailX 只接受与原账户相同的邮箱，不会把另一个邮箱覆盖到这条连接。
              </p>
              <p v-else>
                在系统浏览器中登录邮箱。OpenMailX 随后通过 XOAUTH2 验证 IMAP 收信与 SMTP 发信，凭据不会发送到本机之外的其他服务。
              </p>
            </div>
            <span class="security-chip"><ShieldCheck :size="13" /> PKCE S256</span>
          </div>
          <ul class="oauth-facts">
            <li><Check :size="14" /> 不保存邮箱网页密码</li>
            <li><Check :size="14" /> 自动刷新访问令牌</li>
            <li><Check :size="14" /> 授权失效时可重新连接</li>
          </ul>
        </section>

        <div v-if="oauthFlow" class="oauth-authorization" aria-live="polite">
          <div class="oauth-authorization__status">
            <span><LoaderCircle :size="19" class="spinning" /></span>
            <div>
              <strong>等待你在浏览器中完成授权</strong>
              <p>
                使用 {{ oauthFlow.browserOpened ? "已打开的" : "系统" }}浏览器登录，并允许收信与发信权限。完成后这里会自动验证连接。
              </p>
            </div>
          </div>
          <div class="oauth-authorization__actions">
            <button class="button button--soft button--compact" type="button" @click="resumeOAuth">
              <ExternalLink :size="14" /> {{ oauthFlow.browserOpened ? "再次打开授权页" : "打开授权页" }}
            </button>
            <a
              class="oauth-authorization__link"
              :href="oauthFlow.authorizationUrl"
              target="_blank"
              rel="noopener noreferrer"
            >
              备用授权链接
            </a>
            <button
              class="button button--quiet button--compact"
              type="button"
              :disabled="oauthCancelling"
              @click="cancelOAuth"
            >
              取消授权
            </button>
          </div>
          <p class="oauth-authorization__meta">
            授权请求将在 {{ new Date(oauthFlow.expiresAt).toLocaleTimeString("zh-CN") }} 失效。
            授权时会核对实际登录的邮箱身份。
          </p>
        </div>

        <div v-else-if="oauthProvidersError" class="oauth-config-notice" role="alert">
          <CircleAlert :size="18" />
          <div>
            <strong>无法读取 OAuth 客户端配置</strong>
            <p>{{ oauthProvidersError }}</p>
          </div>
        </div>

        <div
          v-else-if="!oauthProvidersLoading && !selectedOAuthProvider?.configured"
          class="oauth-config-notice"
          role="alert"
        >
          <CircleAlert :size="18" />
          <div>
            <strong>{{ oauthProviderName }} 尚未配置 OAuth 客户端</strong>
            <p>
              请先在数据目录的 <code>&lt;dataDir&gt;/oauth.json</code> 或对应环境变量中填写客户端信息，
              重启 OpenMailX 后再返回授权。详细步骤见 <code>docs/mail-accounts/oauth-setup.md</code>。
            </p>
          </div>
        </div>

        <div v-else-if="!oauthFlow" class="credential-note">
          <LockKeyhole :size="16" />
          <p>
            <strong>访问令牌与刷新令牌只保存在本机加密凭据库。</strong>
            <span>授权完成后会立即验证 IMAP 与 SMTP，只有两者都通过才会创建或更新账户。</span>
          </p>
        </div>
      </template>

      <template v-else-if="isIMAPProvider">
        <section class="account-form__section">
          <div class="account-form__section-head">
            <div>
              <p class="eyebrow">SERVER PRESET</p>
              <h3>服务器配置</h3>
            </div>
            <label class="preset-select">
              <span class="sr-only">服务商预设</span>
              <select v-model="form.preset" @change="applyPreset">
                <option v-for="preset in presets" :key="preset.id" :value="preset.id">{{ preset.label }}</option>
              </select>
            </label>
          </div>
          <p class="form-help">预设只填写服务器地址，不会登录或连接第三方账户。部分服务商需要先在网页设置中开启 IMAP 并生成应用专用密码。</p>
        </section>

        <section class="account-form__section imap-server-section">
          <div class="imap-server-section__title">
            <span><Server :size="17" /></span>
            <div><h3>收信 · IMAP</h3><p>读取文件夹与邮件，并把已读、标记和移动写回服务器。</p></div>
            <span class="security-chip"><ShieldCheck :size="13" /> TLS 1.2+</span>
          </div>
          <div class="form-grid form-grid--endpoint">
            <label class="field imap-server-section__host">
              <span>IMAP 主机</span>
              <input v-model="form.imapHost" autocomplete="off" placeholder="imap.example.com" spellcheck="false" />
            </label>
            <label class="field">
              <span>端口</span>
              <input v-model.number="form.imapPort" type="number" min="1" max="65535" inputmode="numeric" />
            </label>
            <label class="field">
              <span>加密方式</span>
              <select v-model="form.imapSecurity">
                <option value="tls">隐式 TLS</option>
                <option value="starttls">STARTTLS</option>
              </select>
            </label>
          </div>
          <div class="form-grid">
            <label class="field">
              <span>IMAP 用户名</span>
              <input v-model="form.imapUsername" autocomplete="username" placeholder="name@example.com" spellcheck="false" />
            </label>
            <label class="field">
              <span>{{ needsPassword ? "IMAP 密码或应用专用密码" : "IMAP 新密码（可选）" }}</span>
              <span class="password-control">
                <input
                  v-model="form.imapPassword"
                  :type="showSecrets ? 'text' : 'password'"
                  autocomplete="new-password"
                  :placeholder="needsPassword ? '仅发送到本机服务' : '留空以保留已保存凭据'"
                />
                <button
                  type="button"
                  :aria-label="showSecrets ? '隐藏密码' : '显示密码'"
                  @click="showSecrets = !showSecrets"
                >
                  <EyeOff v-if="showSecrets" :size="15" /><Eye v-else :size="15" />
                </button>
              </span>
            </label>
          </div>
        </section>

        <section class="account-form__section imap-server-section">
          <div class="imap-server-section__title">
            <span><KeyRound :size="17" /></span>
            <div><h3>发信 · SMTP</h3><p>发送正文与附件，认证成功后会把副本写入已发送文件夹。</p></div>
            <span class="security-chip"><ShieldCheck :size="13" /> AUTH + TLS</span>
          </div>
          <div class="form-grid form-grid--endpoint">
            <label class="field imap-server-section__host">
              <span>SMTP 主机</span>
              <input v-model="form.smtpHost" autocomplete="off" placeholder="smtp.example.com" spellcheck="false" />
            </label>
            <label class="field">
              <span>端口</span>
              <input v-model.number="form.smtpPort" type="number" min="1" max="65535" inputmode="numeric" />
            </label>
            <label class="field">
              <span>加密方式</span>
              <select v-model="form.smtpSecurity">
                <option value="tls">隐式 TLS</option>
                <option value="starttls">STARTTLS</option>
              </select>
            </label>
          </div>
          <div class="form-grid">
            <label class="field">
              <span>SMTP 用户名</span>
              <input v-model="form.smtpUsername" autocomplete="username" placeholder="name@example.com" spellcheck="false" />
            </label>
            <label class="field">
              <span>{{ needsPassword ? "SMTP 密码或应用专用密码" : "SMTP 新密码（可选）" }}</span>
              <span class="password-control">
                <input
                  v-model="form.smtpPassword"
                  :type="showSecrets ? 'text' : 'password'"
                  autocomplete="new-password"
                  :placeholder="needsPassword ? '仅发送到本机服务' : '留空以保留已保存凭据'"
                />
                <button
                  type="button"
                  :aria-label="showSecrets ? '隐藏密码' : '显示密码'"
                  @click="showSecrets = !showSecrets"
                >
                  <EyeOff v-if="showSecrets" :size="15" /><Eye v-else :size="15" />
                </button>
              </span>
            </label>
          </div>
        </section>

        <div class="credential-note">
          <LockKeyhole :size="16" />
          <p><strong>密码不会出现在 API 响应、MCP 或页面存储中。</strong><span>后端验证成功后，以独立 AES-GCM 密钥加密并写入本机 SQLCipher 数据库；断开账户时会清除凭据。</span></p>
        </div>
      </template>

      <div v-else class="inline-notice">
        <HardDrive :size="18" />
        <p>本地工作区不连接外部服务器。邮件、日历、联系人与任务只保存在当前设备，可离线使用。</p>
      </div>

      <label class="field field--accent">
        <span>识别色</span>
        <div class="accent-row">
          <button
            v-for="color in ['#2563d9', '#d35f39', '#2c8b68', '#9a55d6', '#cf8a1d']"
            :key="color"
            type="button"
            class="accent-swatch"
            :class="{ 'is-selected': form.accent === color }"
            :style="{ '--swatch': color }"
            :aria-label="`选择 ${color}`"
            @click="form.accent = color"
          ></button>
        </div>
      </label>

      <Transition name="connection-progress">
        <ol v-if="submitted && isIMAPProvider" class="connection-progress" aria-label="连接进度">
          <li
            v-for="(label, index) in progressSteps"
            :key="label"
            :class="{ 'is-active': stageNumber === index, 'is-done': stageNumber > index }"
            :aria-current="stageNumber === index ? 'step' : undefined"
          >
            <span>
              <Check v-if="stageNumber > index" :size="13" />
              <LoaderCircle v-else-if="stageNumber === index" :size="13" class="spinning" />
              <b v-else>{{ index + 1 }}</b>
            </span>
            <strong>{{ label }}</strong>
          </li>
        </ol>
      </Transition>

      <div v-if="fieldError" class="form-error account-form__error" role="alert">
        <CircleAlert :size="16" />
        <span>{{ fieldError }}</span>
      </div>

      <div class="dialog-actions account-form__actions">
        <span v-if="isOAuthProvider" class="account-form__summary">
          <ShieldCheck :size="14" /> OAuth 令牌加密保存，授权后立即验证收信与发信
        </span>
        <span v-else-if="!isLocal" class="account-form__summary">
          <CheckCircle2 :size="14" /> 首次同步最近 30 天，之后的增量同步只获取新邮件
        </span>
        <button class="button button--ghost" type="button" :disabled="working" @click="closeDialog">取消</button>
        <button
          class="button button--primary"
          type="submit"
          :disabled="working || oauthUnavailable || oauthCancelling"
        >
          <LoaderCircle v-if="working" :size="15" class="spinning" />
          {{ submitLabel }}
        </button>
      </div>
    </form>
  </ModalShell>
</template>
