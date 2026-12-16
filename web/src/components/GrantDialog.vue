<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import {
  AlertTriangle,
  Archive,
  Check,
  CheckCircle2,
  Copy,
  DatabaseBackup,
  Eye,
  KeyRound,
  PencilLine,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import { api } from "../api";
import { addToast, errorMessage, reloadSettings, state } from "../workspace";
import type { Backup, McpTier } from "../types";

interface GrantSecret {
  grant: { id: string; name: string; tier: McpTier };
  token: string;
}

const emit = defineEmits<{ close: [] }>();
const step = ref<"configure" | "secret">("configure");
const working = ref(false);
const formError = ref("");
const created = ref<GrantSecret | null>(null);
const copied = ref(false);
const form = reactive({
  name: "",
  client: "",
  tier: "BASIC" as McpTier,
  accountIds: [] as string[],
  warningAck: false,
  backupChoice: "" as "" | "created" | "skipped",
});
const tiers = [
  {
    id: "BASIC" as McpTier,
    label: "基础",
    caption: "只看最近一月",
    description: "只读邮件、日历、联系人和任务中最近 30 天变化的内容。",
    features: ["全文搜索与阅读", "严格 30 天内容边界", "不能新增、修改或发送"],
    icon: Eye,
    tone: "blue",
  },
  {
    id: "ADVANCED" as McpTier,
    label: "进阶",
    caption: "只读 · 可添加",
    description: "保留 30 天只读范围，同时允许 AI 助手为你准备新内容。",
    features: ["包含基础档全部能力", "创建邮件草稿与日程", "新增联系人和任务", "不能发送或修改旧数据"],
    icon: PencilLine,
    tone: "green",
  },
  {
    id: "COMPLETE" as McpTier,
    label: "完全",
    caption: "全量 · 可管理",
    description: "访问所选账户的全部数据并执行管理操作，需要额外的桌面确认。",
    features: ["不受 30 天范围限制", "发送、编辑、删除与邀请", "访问全部所选账户数据", "敏感操作必须本人确认"],
    icon: ShieldAlert,
    tone: "amber",
  },
];
const selectedTier = computed(() => tiers.find((tier) => tier.id === form.tier) ?? tiers[0]);
const canCreate = computed(() => {
  if (!form.name.trim() || !form.client.trim()) return false;
  if (form.tier !== "COMPLETE") return true;
  return form.warningAck && form.backupChoice !== "";
});
const accountSelectionLabel = computed(() => {
  if (!form.accountIds.length) return state.accounts.length ? `全部 ${state.accounts.length} 个账户` : "全部账户";
  return `${form.accountIds.length} 个所选账户`;
});

function toggleAccount(id: string): void {
  const index = form.accountIds.indexOf(id);
  if (index >= 0) form.accountIds.splice(index, 1);
  else form.accountIds.push(id);
}

async function createBackupFirst(): Promise<void> {
  working.value = true;
  formError.value = "";
  try {
    await api.post<Backup>("/api/v1/backups");
    form.backupChoice = "created";
    await reloadSettings();
    addToast("加密备份已创建并校验。", "success");
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}

async function createGrant(): Promise<void> {
  if (!canCreate.value) return;
  working.value = true;
  formError.value = "";
  try {
    created.value = await api.post<GrantSecret>("/api/v1/mcp-grants", {
      name: form.name.trim(),
      client: form.client.trim(),
      tier: form.tier,
      accountIds: form.accountIds,
      warningAck: form.warningAck,
      backupChoice: form.backupChoice,
    });
    await reloadSettings();
    step.value = "secret";
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}

async function copyToken(): Promise<void> {
  if (!created.value) return;
  try {
    await navigator.clipboard.writeText(created.value.token);
    copied.value = true;
    window.setTimeout(() => (copied.value = false), 1800);
  } catch {
    formError.value = "无法访问剪贴板，请手动选择并复制密钥。";
  }
}
</script>

<template>
  <ModalShell
    :title="step === 'secret' ? '连接已创建' : '创建 MCP 连接'"
    :eyebrow="step === 'secret' ? 'ONE-TIME SECRET' : 'LOCAL ACCESS CONTROL'"
    size="large"
    @close="emit('close')"
  >
    <template v-if="step === 'configure'">
      <div class="grant-dialog">
        <div class="grant-dialog__intro">
          <span class="intro-icon"><Sparkles :size="20" /></span>
          <div><h3>为每个 AI 客户端单独授权</h3><p>权限与连接绑定，可随时撤销。账户范围在创建时固定为快照，不会自动扩大。</p></div>
        </div>

        <div class="form-grid">
          <label class="field">
            <span>连接名称</span>
            <input v-model="form.name" autofocus placeholder="Claude Desktop · 工作邮箱" />
          </label>
          <label class="field">
            <span>客户端</span>
            <input v-model="form.client" placeholder="Claude Desktop / Cursor / ChatGPT" />
          </label>
        </div>

        <div class="grant-section-title"><div><span>1</span><h3>选择权限档位</h3></div><p>从最小权限开始，需要时再升级。</p></div>
        <div class="tier-grid" role="radiogroup" aria-label="MCP 权限档位">
          <button
            v-for="tier in tiers"
            :key="tier.id"
            class="tier-card"
            :class="[`tier-card--${tier.tone}`, { 'is-selected': form.tier === tier.id }]"
            type="button"
            role="radio"
            :aria-checked="form.tier === tier.id"
            @click="form.tier = tier.id"
          >
            <span class="tier-card__top">
              <span class="tier-card__icon"><component :is="tier.icon" :size="19" /></span>
              <span v-if="form.tier === tier.id" class="tier-card__check"><Check :size="13" /></span>
            </span>
            <strong>{{ tier.label }}</strong>
            <small>{{ tier.caption }}</small>
            <p>{{ tier.description }}</p>
            <ul><li v-for="feature in tier.features" :key="feature"><Check :size="13" /> {{ feature }}</li></ul>
          </button>
        </div>

        <div class="grant-section-title"><div><span>2</span><h3>选择可访问账户</h3></div><p>当前：{{ accountSelectionLabel }}</p></div>
        <div class="account-picker">
          <button
            v-for="account in state.accounts"
            :key="account.id"
            type="button"
            class="account-pick"
            :class="{ 'is-selected': form.accountIds.includes(account.id) }"
            @click="toggleAccount(account.id)"
          >
            <span class="account-dot" :style="{ '--account-color': account.accent }">{{ account.name.slice(0, 1).toUpperCase() }}</span>
            <span><strong>{{ account.name }}</strong><small>{{ account.email }}</small></span>
            <span class="fake-check"><Check v-if="form.accountIds.includes(account.id)" :size="13" /></span>
          </button>
          <p v-if="!state.accounts.length" class="inline-empty">还没有邮箱账户。未选择任何账户时，授权将保持为空。</p>
        </div>

        <Transition name="risk-reveal">
          <section v-if="form.tier === 'COMPLETE'" class="risk-panel">
            <header>
              <span><AlertTriangle :size="20" /></span>
              <div><h3>完全访问会扩大数据风险</h3><p>请先理解这项选择的影响。</p></div>
            </header>
            <ul class="risk-list">
              <li><strong>全量内容：</strong>连接可读取所选账户自创建以来的邮件、附件清单、日历、联系人和任务，不受 30 天限制。</li>
              <li><strong>主动操作：</strong>连接可以发送邮件、编辑或删除记录、向参与者发送日程邀请。</li>
              <li><strong>仍然保留的边界：</strong>撤销现有凭据和发送邮件必须在当前桌面端由你本人确认；新建 MCP 授权或 API 令牌始终只能在桌面端完成，防止连接自行扩权。</li>
              <li><strong>客户端风险：</strong>若 MCP 客户端或其中的提示遭到攻击，敏感数据可能被读取。停止使用时请立即撤销。</li>
            </ul>
            <label class="risk-ack">
              <input v-model="form.warningAck" type="checkbox" />
              <span class="fake-check"><Check v-if="form.warningAck" :size="13" /></span>
              <span><strong>我已阅读以上风险，并确认只授权给我信任的客户端。</strong><small>此确认会与授权一起记录在本机审计日志中。</small></span>
            </label>
            <div class="backup-choice">
              <div class="backup-choice__heading">
                <DatabaseBackup :size="19" />
                <div><strong>启用前先留一份可恢复的备份</strong><small>备份使用当前工作区密钥加密，只保存在此设备。</small></div>
              </div>
              <div class="backup-choice__options">
                <button type="button" class="backup-option" :class="{ 'is-selected': form.backupChoice === 'created' }" :disabled="working || !form.warningAck" @click="createBackupFirst">
                  <span><ShieldCheck :size="18" /></span>
                  <div><strong>{{ form.backupChoice === 'created' ? "加密备份已创建" : "立即创建并校验备份" }}</strong><small>推荐 · SQLCipher 数据库在线快照</small></div>
                  <CheckCircle2 v-if="form.backupChoice === 'created'" :size="18" />
                </button>
                <button type="button" class="backup-option backup-option--skip" :class="{ 'is-selected': form.backupChoice === 'skipped' }" :disabled="!form.warningAck" @click="form.backupChoice = 'skipped'">
                  <span><Archive :size="18" /></span>
                  <div><strong>我了解风险，暂时跳过备份</strong><small>建议之后在“备份”页面创建</small></div>
                  <CheckCircle2 v-if="form.backupChoice === 'skipped'" :size="18" />
                </button>
              </div>
            </div>
          </section>
        </Transition>

        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions grant-dialog__actions">
          <div class="grant-summary"><ShieldCheck :size="16" /><span>{{ selectedTier.label }}权限 · {{ accountSelectionLabel }}</span></div>
          <div>
            <button class="button button--ghost" type="button" @click="emit('close')">取消</button>
            <button class="button button--primary" type="button" :disabled="working || !canCreate" @click="createGrant">
              <KeyRound :size="16" /> {{ working ? "正在创建…" : form.tier === "COMPLETE" ? "确认风险并创建连接" : "创建安全连接" }}
            </button>
          </div>
        </div>
      </div>
    </template>

    <template v-else>
      <div class="secret-step">
        <div class="secret-step__success"><span><CheckCircle2 :size="26" /></span><h3>{{ created?.grant.name }} 已准备好</h3><p>把下面的 MCP 密钥添加到客户端配置。密钥只显示这一次，OpenMailX 只保存不可逆哈希。</p></div>
        <div class="token-reveal">
          <div class="token-reveal__top"><span><KeyRound :size="16" /> MCP 密钥</span><span>{{ created?.grant.tier }} ACCESS</span></div>
          <code>{{ created?.token }}</code>
          <button class="button button--soft button--compact" type="button" @click="copyToken">
            <Check v-if="copied" :size="15" /><Copy v-else :size="15" /> {{ copied ? "已复制" : "复制密钥" }}
          </button>
        </div>
        <div class="endpoint-card">
          <span>STREAMABLE HTTP</span>
          <code>{{ api.baseUrl() }}/mcp</code>
          <small>请求头：<code>Authorization: Bearer &lt;密钥&gt;</code></small>
        </div>
        <div class="inline-notice"><ShieldCheck :size="18" /><p>连接创建后已立即生效。可以在“MCP 与访问”中查看使用时间并随时撤销。</p></div>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions">
          <button class="button button--primary" type="button" @click="emit('close')">我已安全保存密钥</button>
        </div>
      </div>
    </template>
  </ModalShell>
</template>
