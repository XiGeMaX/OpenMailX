<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  BellRing,
  CheckCircle2,
  CircleAlert,
  LoaderCircle,
  Pencil,
  Plus,
  RefreshCw,
  Send,
  Trash2,
} from "lucide-vue-next";
import UiSelect from "./UiSelect.vue";
import { api } from "../api";
import { addToast, errorMessage } from "../workspace";
import { relativeTime } from "../format";
import type {
  NotificationChannel,
  NotificationChannelInput,
  NotificationChannelType,
  NotificationDelivery,
} from "../types";

const { t } = useI18n();
const channels = ref<NotificationChannel[]>([]);
const deliveries = ref<NotificationDelivery[]>([]);
const loading = ref(true);
const saving = ref(false);
const composerOpen = ref(false);
const editingID = ref("");
const testingID = ref("");
const togglingID = ref("");
const confirmDeleteID = ref("");
const formError = ref("");
let refreshTimer: number | undefined;

const channelTypes: NotificationChannelType[] = [
  "webhook",
  "ntfy",
  "bark",
  "telegram",
  "discord",
  "slack",
  "feishu",
  "dingtalk",
];
const typeOptions = computed(() =>
  channelTypes.map((type) => ({
    value: type,
    label: typeLabel(type),
  })),
);

const form = reactive({
  name: "",
  type: "ntfy" as NotificationChannelType,
  url: "",
  serverUrl: "",
  target: "",
  group: "",
  token: "",
  secret: "",
});

const editing = computed(() => channels.value.find((channel) => channel.id === editingID.value));
const usesURL = computed(() =>
  ["webhook", "discord", "slack", "feishu", "dingtalk"].includes(form.type),
);
const usesServer = computed(() => form.type === "ntfy" || form.type === "bark");
const usesTarget = computed(() =>
  ["ntfy", "bark", "telegram"].includes(form.type),
);
const usesToken = computed(() => form.type === "ntfy" || form.type === "telegram");
const usesSecret = computed(() =>
  ["webhook", "feishu", "dingtalk"].includes(form.type),
);
const activeChannels = computed(() => channels.value.filter((channel) => channel.enabled).length);

function typeLabel(type: string): string {
  return t(`notifications.types.${type}`);
}

function defaultServer(type: NotificationChannelType): string {
  if (type === "ntfy") return "https://ntfy.sh";
  if (type === "bark") return "https://api.day.app";
  return "";
}

function changeType(): void {
  if (usesServer.value) {
    form.serverUrl = defaultServer(form.type);
  } else {
    form.serverUrl = "";
  }
  form.url = "";
  form.target = "";
  form.group = "";
  form.token = "";
  form.secret = "";
}

function resetForm(type: NotificationChannelType = "ntfy"): void {
  editingID.value = "";
  form.name = "";
  form.type = type;
  form.url = "";
  form.serverUrl = defaultServer(type);
  form.target = "";
  form.group = "";
  form.token = "";
  form.secret = "";
  formError.value = "";
}

function openCreate(): void {
  resetForm();
  composerOpen.value = true;
}

function openEdit(channel: NotificationChannel): void {
  editingID.value = channel.id;
  form.name = channel.name;
  form.type = channel.type;
  form.url = "";
  form.serverUrl = "";
  form.target = "";
  form.group = channel.group || "";
  form.token = "";
  form.secret = "";
  formError.value = "";
  composerOpen.value = true;
}

function closeComposer(): void {
  composerOpen.value = false;
  resetForm();
}

function validateForm(): boolean {
  formError.value = "";
  if (!form.name.trim()) {
    formError.value = t("notifications.validation.name");
    return false;
  }
  if (usesURL.value && !editing.value && !form.url.trim()) {
    formError.value = t("notifications.validation.url");
    return false;
  }
  if (usesServer.value && !editing.value && !form.serverUrl.trim()) {
    formError.value = t("notifications.validation.server");
    return false;
  }
  if (usesTarget.value && !editing.value && !form.target.trim()) {
    formError.value = form.type === "telegram"
      ? t("notifications.validation.chat")
      : t("notifications.validation.target");
    return false;
  }
  if (form.type === "telegram" && !editing.value && !form.token.trim()) {
    formError.value = t("notifications.validation.token");
    return false;
  }
  return true;
}

function savePayload(): NotificationChannelInput {
  const payload: NotificationChannelInput = {
    name: form.name.trim(),
    type: form.type,
    url: form.url.trim(),
    serverUrl: form.serverUrl.trim(),
    target: form.target.trim(),
    group: form.group.trim(),
  };
  if (form.token) payload.token = form.token;
  if (form.secret) payload.secret = form.secret;
  return payload;
}

async function loadChannels(): Promise<void> {
  const response = await api.get<{ items: NotificationChannel[] }>("/api/v1/notification-channels");
  channels.value = response.items;
}

async function loadDeliveries(silent = false): Promise<void> {
  if (!silent) loading.value = true;
  try {
    const response = await api.get<{ items: NotificationDelivery[] }>("/api/v1/notification-deliveries?limit=30");
    deliveries.value = response.items;
  } catch {
    if (!silent) deliveries.value = [];
  } finally {
    if (!silent) loading.value = false;
  }
}

async function refreshAll(silent = false): Promise<void> {
  try {
    await Promise.all([loadChannels(), loadDeliveries(silent)]);
  } catch (error) {
    if (!silent) addToast(errorMessage(error), "danger");
  }
}

async function saveChannel(): Promise<void> {
  if (saving.value || !validateForm()) return;
  saving.value = true;
  try {
    if (editingID.value) {
      await api.patch<NotificationChannel>(
        `/api/v1/notification-channels/${encodeURIComponent(editingID.value)}`,
        savePayload(),
      );
      addToast(t("notifications.toast.updated"), "success");
    } else {
      await api.post<NotificationChannel>("/api/v1/notification-channels", savePayload());
      addToast(t("notifications.toast.created"), "success");
    }
    await refreshAll();
    closeComposer();
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    saving.value = false;
  }
}

async function toggleChannel(channel: NotificationChannel): Promise<void> {
  togglingID.value = channel.id;
  try {
    await api.patch<NotificationChannel>(
      `/api/v1/notification-channels/${encodeURIComponent(channel.id)}`,
      { enabled: !channel.enabled },
    );
    await loadChannels();
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    togglingID.value = "";
  }
}

async function testChannel(channel: NotificationChannel): Promise<void> {
  testingID.value = channel.id;
  try {
    await api.post(`/api/v1/notification-channels/${encodeURIComponent(channel.id)}/test`);
    addToast(t("notifications.toast.testPassed", { channel: channel.name }), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
    await loadDeliveries(true);
  } finally {
    testingID.value = "";
  }
}

async function deleteChannel(channel: NotificationChannel): Promise<void> {
  try {
    await api.delete(`/api/v1/notification-channels/${encodeURIComponent(channel.id)}`);
    confirmDeleteID.value = "";
    addToast(t("notifications.toast.deleted"), "neutral");
    if (editingID.value === channel.id) closeComposer();
    await refreshAll();
  } catch (error) {
    addToast(errorMessage(error), "danger");
  }
}

function statusLabel(status: string): string {
  return t(`notifications.delivery.status.${status}`);
}

function statusTone(status: string): string {
  if (status === "sent") return "ok";
  if (status === "failed") return "error";
  return "busy";
}

onMounted(() => {
  void refreshAll();
  refreshTimer = window.setInterval(() => void loadDeliveries(true), 10000);
});

onBeforeUnmount(() => {
  if (refreshTimer !== undefined) window.clearInterval(refreshTimer);
});
</script>

<template>
  <div class="notifications-panel">
    <section class="settings-intro notifications-intro">
      <div>
        <p class="eyebrow">{{ t("notifications.eyebrow") }}</p>
        <h2>{{ t("notifications.title") }}</h2>
        <p>{{ t("notifications.description") }}</p>
      </div>
      <button class="button button--primary" type="button" @click="openCreate">
        <Plus :size="16" /> {{ t("notifications.add") }}
      </button>
    </section>

    <section v-if="composerOpen" class="notification-composer" aria-live="polite">
      <header>
        <div>
          <p class="eyebrow">{{ editing ? t("notifications.editEyebrow") : t("notifications.createEyebrow") }}</p>
          <h3>{{ editing ? t("notifications.editTitle", { name: editing.name }) : t("notifications.createTitle") }}</h3>
        </div>
        <button class="button button--ghost button--compact" type="button" @click="closeComposer">
          {{ t("actions.cancel") }}
        </button>
      </header>
      <form class="notification-form" @submit.prevent="saveChannel">
        <label class="field">
          <span>{{ t("notifications.fields.name") }}</span>
          <input v-model="form.name" maxlength="120" :placeholder="t('notifications.placeholders.name')" autofocus />
        </label>
        <label class="field">
          <span>{{ t("notifications.fields.type") }}</span>
          <UiSelect
            v-model="form.type"
            :options="typeOptions"
            :disabled="Boolean(editing)"
            :aria-label="t('notifications.fields.type')"
            @change="changeType"
          />
        </label>

        <label v-if="usesURL" class="field notification-form__wide">
          <span>{{ form.type === "webhook" ? t("notifications.fields.webhookUrl") : t("notifications.fields.url") }}</span>
          <input
            v-model="form.url"
            type="url"
            inputmode="url"
            autocomplete="off"
            spellcheck="false"
            :placeholder="editing ? t('notifications.placeholders.keepConfigured') : 'https://...'"
          />
        </label>
        <label v-if="usesServer" class="field notification-form__wide">
          <span>{{ t("notifications.fields.serverUrl") }}</span>
          <input
            v-model="form.serverUrl"
            type="url"
            inputmode="url"
            spellcheck="false"
            :placeholder="editing ? t('notifications.placeholders.keepConfigured') : defaultServer(form.type)"
          />
        </label>
        <label v-if="usesToken" class="field">
          <span>{{ form.type === "telegram" ? t("notifications.fields.botToken") : t("notifications.fields.accessToken") }}</span>
          <input
            v-model="form.token"
            type="password"
            autocomplete="new-password"
            :placeholder="editing?.tokenConfigured ? t('notifications.placeholders.keepConfigured') : t('notifications.placeholders.optional')"
          />
          <small v-if="editing?.tokenConfigured">{{ t("notifications.fields.configured") }}</small>
        </label>
        <label v-if="usesTarget" class="field">
          <span>{{ form.type === "telegram" ? t("notifications.fields.chatId") : form.type === "bark" ? t("notifications.fields.deviceKey") : t("notifications.fields.topic") }}</span>
          <input
            v-model="form.target"
            autocomplete="off"
            spellcheck="false"
            :placeholder="editing ? t('notifications.placeholders.keepConfigured') : ''"
          />
        </label>
        <label v-if="form.type === 'bark'" class="field">
          <span>{{ t("notifications.fields.group") }}</span>
          <input v-model="form.group" :placeholder="t('notifications.placeholders.optional')" />
        </label>
        <label v-if="usesSecret && form.type !== 'webhook'" class="field">
          <span>{{ t("notifications.fields.signingSecret") }}</span>
          <input
            v-model="form.secret"
            type="password"
            autocomplete="new-password"
            :placeholder="editing?.secretConfigured ? t('notifications.placeholders.keepConfigured') : t('notifications.placeholders.optional')"
          />
          <small v-if="editing?.secretConfigured">{{ t("notifications.fields.configured") }}</small>
        </label>
        <label v-if="form.type === 'webhook'" class="field">
          <span>{{ t("notifications.fields.signingSecret") }}</span>
          <input
            v-model="form.secret"
            type="password"
            autocomplete="new-password"
            :placeholder="editing?.secretConfigured ? t('notifications.placeholders.keepConfigured') : t('notifications.placeholders.optional')"
          />
          <small>{{ t("notifications.fields.webhookSecretHelp") }}</small>
        </label>

        <div v-if="formError" class="form-error notification-form__wide" role="alert">
          <CircleAlert :size="15" /> {{ formError }}
        </div>
        <footer class="notification-form__actions">
          <span><BellRing :size="14" /> {{ t("notifications.formNote") }}</span>
          <button class="button button--ghost" type="button" :disabled="saving" @click="closeComposer">
            {{ t("actions.cancel") }}
          </button>
          <button class="button button--primary" type="submit" :disabled="saving">
            <LoaderCircle v-if="saving" :size="15" class="spinning" />
            {{ saving ? t("notifications.saving") : editing ? t("actions.saveChanges") : t("notifications.create") }}
          </button>
        </footer>
      </form>
    </section>

    <div class="section-heading notifications-heading">
      <div>
        <h3>{{ t("notifications.channelsTitle") }}</h3>
        <p>{{ t("notifications.channelsSummary", { active: activeChannels, total: channels.length }) }}</p>
      </div>
      <button class="button button--quiet button--compact" type="button" :disabled="loading" @click="refreshAll()">
        <RefreshCw :size="14" :class="{ spinning: loading }" /> {{ t("actions.refresh") }}
      </button>
    </div>

    <div v-if="channels.length" class="notification-channel-list">
      <article v-for="channel in channels" :key="channel.id" class="notification-channel" :class="{ 'is-disabled': !channel.enabled }">
        <span class="notification-channel__mark"><BellRing :size="17" /></span>
        <div class="notification-channel__copy">
          <div>
            <h3>{{ channel.name }}</h3>
            <span>{{ typeLabel(channel.type) }}</span>
          </div>
          <p>
            <span class="notification-target">{{ channel.targetSummary }}</span>
            <span v-if="channel.tokenConfigured">{{ t("notifications.fields.tokenReady") }}</span>
            <span v-if="channel.secretConfigured">{{ t("notifications.fields.signatureReady") }}</span>
          </p>
        </div>
        <button
          class="notification-toggle"
          type="button"
          role="switch"
          :aria-checked="channel.enabled"
          :aria-label="channel.enabled ? t('notifications.disable', { name: channel.name }) : t('notifications.enable', { name: channel.name })"
          :disabled="togglingID === channel.id"
          @click="toggleChannel(channel)"
        >
          <span></span>
        </button>
        <div class="notification-channel__actions">
          <button class="button button--quiet button--compact" type="button" :disabled="testingID === channel.id" @click="testChannel(channel)">
            <LoaderCircle v-if="testingID === channel.id" :size="14" class="spinning" />
            <Send v-else :size="14" /> {{ t("notifications.test") }}
          </button>
          <button class="button button--quiet button--compact" type="button" @click="openEdit(channel)">
            <Pencil :size="14" /> {{ t("actions.edit") }}
          </button>
          <button class="button button--danger-quiet button--compact" type="button" @click="confirmDeleteID = channel.id">
            <Trash2 :size="14" /> {{ t("actions.delete") }}
          </button>
        </div>
        <div v-if="confirmDeleteID === channel.id" class="notification-delete-confirm" role="alert">
          <span><Trash2 :size="15" /></span>
          <p><strong>{{ t("notifications.deleteTitle", { name: channel.name }) }}</strong>{{ t("notifications.deleteBody") }}</p>
          <button class="button button--ghost button--compact" type="button" @click="confirmDeleteID = ''">{{ t("actions.cancel") }}</button>
          <button class="button button--danger-solid button--compact" type="button" @click="deleteChannel(channel)">{{ t("actions.delete") }}</button>
        </div>
      </article>
    </div>
    <div v-else-if="!loading" class="module-empty module-empty--bordered notifications-empty">
      <BellRing :size="28" />
      <h3>{{ t("notifications.emptyTitle") }}</h3>
      <p>{{ t("notifications.emptyBody") }}</p>
      <button class="button button--primary" type="button" @click="openCreate">
        <Plus :size="15" /> {{ t("notifications.addFirst") }}
      </button>
    </div>

    <div class="section-heading notifications-heading notifications-history-heading">
      <div>
        <h3>{{ t("notifications.historyTitle") }}</h3>
        <p>{{ t("notifications.historyBody") }}</p>
      </div>
    </div>
    <div v-if="deliveries.length" class="notification-deliveries">
      <div v-for="delivery in deliveries" :key="delivery.id" class="notification-delivery">
        <span class="notification-delivery__status" :class="`is-${statusTone(delivery.status)}`">
          <CheckCircle2 v-if="delivery.status === 'sent'" :size="14" />
          <CircleAlert v-else :size="14" />
        </span>
        <div>
          <strong>{{ delivery.subject || t("notifications.delivery.test") }}</strong>
          <p>{{ delivery.channelName }} · {{ statusLabel(delivery.status) }} · {{ relativeTime(delivery.createdAt) }}</p>
          <small v-if="delivery.lastError">{{ delivery.lastError }}</small>
        </div>
        <span v-if="delivery.attempts">{{ t("notifications.delivery.attempts", { count: delivery.attempts }) }}</span>
      </div>
    </div>
    <p v-else-if="!loading" class="notification-history-empty">{{ t("notifications.historyEmpty") }}</p>
  </div>
</template>
