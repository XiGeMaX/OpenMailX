<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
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
import MotionTabSlider from "./MotionTabSlider.vue";
import { api, copyText } from "../api";
import { addToast, errorMessage, reloadSettings, state } from "../workspace";
import type { Backup, McpTier } from "../types";

const { t } = useI18n();
interface GrantSecret {
  grant: { id: string; name: string; tier: McpTier };
  token: string;
}

const props = withDefaults(defineProps<{ mcpURL?: string }>(), { mcpURL: "" });
const emit = defineEmits<{ close: [] }>();
const mcpEndpoint = computed(() => props.mcpURL || `${api.baseUrl()}/mcp`);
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
const tiers = computed(() => [
  {
    id: "BASIC" as McpTier,
    label: t("tiers.basic"),
    caption: t("grant.tiers.basicCaption"),
    description: t("grant.tiers.basicDescription"),
    features: [t("grant.tiers.basicFeature1"), t("grant.tiers.basicFeature2"), t("grant.tiers.basicFeature3")],
    icon: Eye,
    tone: "blue",
  },
  {
    id: "ADVANCED" as McpTier,
    label: t("tiers.advanced"),
    caption: t("grant.tiers.advancedCaption"),
    description: t("grant.tiers.advancedDescription"),
    features: [t("grant.tiers.advancedFeature1"), t("grant.tiers.advancedFeature2"), t("grant.tiers.advancedFeature3"), t("grant.tiers.advancedFeature4")],
    icon: PencilLine,
    tone: "green",
  },
  {
    id: "COMPLETE" as McpTier,
    label: t("tiers.complete"),
    caption: t("grant.tiers.completeCaption"),
    description: t("grant.tiers.completeDescription"),
    features: [t("grant.tiers.completeFeature1"), t("grant.tiers.completeFeature2"), t("grant.tiers.completeFeature3"), t("grant.tiers.completeFeature4")],
    icon: ShieldAlert,
    tone: "amber",
  },
]);
const selectedTier = computed(() => tiers.value.find((tier) => tier.id === form.tier) ?? tiers.value[0]);
const canCreate = computed(() => {
  if (!form.name.trim() || !form.client.trim()) return false;
  if (form.tier !== "COMPLETE") return true;
  return form.warningAck && form.backupChoice !== "";
});
const accountSelectionLabel = computed(() => {
  if (!form.accountIds.length) {
    return state.accounts.length
      ? t("grant.accounts.allCount", { count: state.accounts.length })
      : t("settings.access.noAccountScope");
  }
  return t("grant.accounts.selected", { count: form.accountIds.length });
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
    addToast(t("grant.backup.createdToast"), "success");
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
    await copyText(created.value.token);
    copied.value = true;
    window.setTimeout(() => (copied.value = false), 1800);
  } catch {
    formError.value = t("grant.clipboardUnavailable");
  }
}
</script>

<template>
  <ModalShell
    :title="step === 'secret' ? t('grant.titleCreated') : t('grant.titleCreate')"
    :eyebrow="step === 'secret' ? t('grant.eyebrowSecret') : t('grant.eyebrowCreate')"
    size="large"
    @close="emit('close')"
  >
    <template v-if="step === 'configure'">
      <div class="grant-dialog">
        <div class="grant-dialog__intro">
          <span class="intro-icon"><Sparkles :size="20" /></span>
          <div><h3>{{ t("grant.introTitle") }}</h3><p>{{ t("grant.introBody") }}</p></div>
        </div>

        <div class="form-grid">
          <label class="field">
            <span>{{ t("grant.fields.name") }}</span>
            <input v-model="form.name" autofocus :placeholder="t('grant.placeholders.name')" />
          </label>
          <label class="field">
            <span>{{ t("grant.fields.client") }}</span>
            <input v-model="form.client" placeholder="Claude Desktop / Cursor / ChatGPT" />
          </label>
        </div>

        <div class="grant-section-title"><div><span>1</span><h3>{{ t("grant.permissions.title") }}</h3></div><p>{{ t("grant.permissions.note") }}</p></div>
        <div class="tier-grid motion-choice" role="radiogroup" :aria-label="t('grant.permissions.label')">
          <button
            v-for="tier in tiers"
            :key="tier.id"
            class="tier-card"
            :class="[`tier-card--${tier.tone}`, { 'is-selected': form.tier === tier.id }]"
            :style="{ '--choice-color': 'var(--tier-color)', '--choice-soft': 'var(--tier-soft)' }"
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
            <MotionTabSlider
              :active="form.tier === tier.id"
              layout-id="grant-tier-slider"
              border-radius="var(--radius-md)"
              variant="tone"
            />
          </button>
        </div>

        <div class="grant-section-title"><div><span>2</span><h3>{{ t("grant.accounts.title") }}</h3></div><p>{{ t("grant.accounts.current", { selection: accountSelectionLabel }) }}</p></div>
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
          <p v-if="!state.accounts.length" class="inline-empty">{{ t("grant.accounts.empty") }}</p>
        </div>

        <Transition name="risk-reveal">
          <section v-if="form.tier === 'COMPLETE'" class="risk-panel">
            <header>
              <span><AlertTriangle :size="20" /></span>
              <div><h3>{{ t("grant.risk.title") }}</h3><p>{{ t("grant.risk.note") }}</p></div>
            </header>
            <ul class="risk-list">
              <li><strong>{{ t("grant.risk.fullTitle") }}</strong>{{ t("grant.risk.fullBody") }}</li>
              <li><strong>{{ t("grant.risk.actionsTitle") }}</strong>{{ t("grant.risk.actionsBody") }}</li>
              <li><strong>{{ t("grant.risk.boundaryTitle") }}</strong>{{ t("grant.risk.boundaryBody") }}</li>
              <li><strong>{{ t("grant.risk.clientTitle") }}</strong>{{ t("grant.risk.clientBody") }}</li>
            </ul>
            <label class="risk-ack">
              <input v-model="form.warningAck" type="checkbox" />
              <span class="fake-check"><Check v-if="form.warningAck" :size="13" /></span>
              <span><strong>{{ t("grant.risk.ackTitle") }}</strong><small>{{ t("grant.risk.ackNote") }}</small></span>
            </label>
            <div class="backup-choice">
              <div class="backup-choice__heading">
                <DatabaseBackup :size="19" />
                <div><strong>{{ t("grant.backup.title") }}</strong><small>{{ t("grant.backup.note") }}</small></div>
              </div>
              <div class="backup-choice__options motion-choice">
                <button type="button" class="backup-option" :class="{ 'is-selected': form.backupChoice === 'created' }" :disabled="working || !form.warningAck" @click="createBackupFirst">
                  <span><ShieldCheck :size="18" /></span>
                  <div><strong>{{ form.backupChoice === 'created' ? t("grant.backup.created") : t("grant.backup.createNow") }}</strong><small>{{ t("grant.backup.recommended") }}</small></div>
                  <CheckCircle2 v-if="form.backupChoice === 'created'" :size="18" />
                  <MotionTabSlider
                    :active="form.backupChoice === 'created'"
                    layout-id="grant-backup-slider"
                    border-radius="var(--radius-sm)"
                    variant="tone"
                  />
                </button>
                <button type="button" class="backup-option backup-option--skip" :class="{ 'is-selected': form.backupChoice === 'skipped' }" :disabled="!form.warningAck" @click="form.backupChoice = 'skipped'">
                  <span><Archive :size="18" /></span>
                  <div><strong>{{ t("grant.backup.skip") }}</strong><small>{{ t("grant.backup.skipNote") }}</small></div>
                  <CheckCircle2 v-if="form.backupChoice === 'skipped'" :size="18" />
                  <MotionTabSlider
                    :active="form.backupChoice === 'skipped'"
                    layout-id="grant-backup-slider"
                    border-radius="var(--radius-sm)"
                    variant="tone"
                  />
                </button>
              </div>
            </div>
          </section>
        </Transition>

        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions grant-dialog__actions">
          <div class="grant-summary"><ShieldCheck :size="16" /><span>{{ t("grant.summary", { tier: selectedTier.label, accounts: accountSelectionLabel }) }}</span></div>
          <div>
            <button class="button button--ghost" type="button" @click="emit('close')">{{ t("actions.cancel") }}</button>
            <button class="button button--primary" type="button" :disabled="working || !canCreate" @click="createGrant">
              <KeyRound :size="16" /> {{ working ? t("common.creating") : form.tier === "COMPLETE" ? t("grant.confirmRisk") : t("grant.createSecure") }}
            </button>
          </div>
        </div>
      </div>
    </template>

    <template v-else>
      <div class="secret-step">
        <div class="secret-step__success"><span><CheckCircle2 :size="26" /></span><h3>{{ t("grant.secret.title", { name: created?.grant.name }) }}</h3><p>{{ t("grant.secret.description") }}</p></div>
        <div class="token-reveal">
          <div class="token-reveal__top"><span><KeyRound :size="16" /> {{ t("grant.secret.keyLabel") }}</span><span>{{ t("grant.secret.accessLabel", { tier: created?.grant.tier }) }}</span></div>
          <code>{{ created?.token }}</code>
          <button class="button button--soft button--compact" type="button" @click="copyToken">
            <Check v-if="copied" :size="15" /><Copy v-else :size="15" /> {{ copied ? t("actions.copied") : t("grant.secret.copy") }}
          </button>
        </div>
        <div class="endpoint-card">
          <span>{{ t("grant.secret.transport") }}</span>
          <code>{{ mcpEndpoint }}</code>
          <small>{{ t("grant.secret.header") }}<code>Authorization: Bearer &lt;{{ t("grant.secret.keyPlaceholder") }}&gt;</code></small>
        </div>
        <div class="inline-notice"><ShieldCheck :size="18" /><p>{{ t("grant.secret.notice") }}</p></div>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions">
          <button class="button button--primary" type="button" @click="emit('close')">{{ t("grant.secret.savedClose") }}</button>
        </div>
      </div>
    </template>
  </ModalShell>
</template>
