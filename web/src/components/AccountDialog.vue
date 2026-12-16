<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from "vue";
import {
  Check,
  CheckCircle2,
  CircleAlert,
  Eye,
  EyeOff,
  HardDrive,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  Server,
  ShieldCheck,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import { api, ApiError } from "../api";
import { addToast, createLocalWorkspace, errorMessage, loadWorkspace, state } from "../workspace";
import type { Account, AccountConnection, IMAPConnectionInput } from "../types";

type Security = "tls" | "starttls";
type ProgressStage = "idle" | "verify" | "commit" | "sync" | "done";

const props = defineProps<{ account?: Account | null }>();
const emit = defineEmits<{ close: [] }>();

const providers = [
  { id: "imap", label: "IMAP / SMTP 邮箱", note: "验证后加密保存，支持主流标准邮箱", icon: Server },
  { id: "local", label: "本地工作区", note: "完全离线，不连接外部邮件服务器", icon: HardDrive },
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
    label: "QQ 邮箱",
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
];

const editingAccount = computed(() => (props.account?.provider === "imap" ? props.account : null));
const existingConnection = computed(() =>
  editingAccount.value
    ? state.connections.find((connection) => connection.accountId === editingAccount.value?.id)
    : undefined,
);
const isEditing = computed(() => Boolean(editingAccount.value));
const isLocal = computed(() => form.provider === "local" && !isEditing.value);
const needsPassword = computed(() => !isEditing.value || !existingConnection.value?.enabled);
const working = computed(() => stage.value === "verify" || stage.value === "commit" || stage.value === "sync");
const wasDisconnected = Boolean(existingConnection.value && !existingConnection.value.enabled);

const form = reactive({
  provider: "imap",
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
  if (working.value) return stage.value === "verify" ? "正在验证服务器…" : "正在保存连接…";
  if (isLocal.value) return "创建本地账户";
  if (existingConnection.value && !existingConnection.value.enabled) return "重新连接并同步";
  return isEditing.value ? "保存连接更改" : "验证并连接邮箱";
});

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
  if (isLocal.value) return true;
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

function fieldMessage(error: unknown): string {
  if (error instanceof ApiError && error.code === "MAIL_CONNECTION_FAILED") {
    const field = (error.details as { field?: string } | undefined)?.field;
    if (field === "imap") return "IMAP 验证未通过。请检查服务器、端口、加密方式和凭据。";
    if (field === "smtp") return "SMTP 验证未通过。请检查服务器、端口、加密方式和凭据。";
  }
  return errorMessage(error);
}

async function submit(): Promise<void> {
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
    :title="isEditing ? '编辑邮箱连接' : '连接邮箱账户'"
    eyebrow="LOCAL-FIRST MAIL"
    :size="isLocal ? 'medium' : 'large'"
    @close="emit('close')"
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
          @click="form.provider = provider.id"
        >
          <span class="provider-option__icon"><component :is="provider.icon" :size="21" /></span>
          <span class="provider-option__copy">
            <strong>{{ provider.label }}</strong>
            <small>{{ provider.note }}</small>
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
            <input v-model="form.email" type="email" autocomplete="email" placeholder="hello@example.com" />
          </label>
        </div>
      </section>

      <template v-if="!isLocal">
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
        <ol v-if="submitted && !isLocal" class="connection-progress" aria-label="连接进度">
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
        <span v-if="!isLocal" class="account-form__summary">
          <CheckCircle2 :size="14" /> 首次同步最近 30 天，之后的增量同步只获取新邮件
        </span>
        <button class="button button--ghost" type="button" :disabled="working" @click="emit('close')">取消</button>
        <button class="button button--primary" type="submit" :disabled="working">
          <LoaderCircle v-if="working" :size="15" class="spinning" />
          {{ submitLabel }}
        </button>
      </div>
    </form>
  </ModalShell>
</template>
