<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import { Check, Copy, KeyRound, LoaderCircle, RefreshCw, ShieldCheck } from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import UiDateTimePicker from "./UiDateTimePicker.vue";
import UiSelect from "./UiSelect.vue";
import { api } from "../api";
import { addToast, errorMessage } from "../workspace";
import { dateTime } from "../format";
import type { Invitation } from "../types";

const { t } = useI18n();
const emit = defineEmits<{ close: []; created: [invitation: Invitation] }>();
const code = ref("");
const label = ref("");
const maxUses = ref(1);
const expiresAt = ref("");
const working = ref(false);
const formError = ref("");
const created = ref<Invitation | null>(null);
const copied = ref(false);
const maxUseOptions = computed(() => [
  { value: 1, label: t("invite.useCount", { count: 1 }) },
  { value: 5, label: t("invite.useCount", { count: 5 }) },
  { value: 10, label: t("invite.useCount", { count: 10 }) },
  { value: 25, label: t("invite.useCount", { count: 25 }) },
  { value: 100, label: t("invite.useCount", { count: 100 }) },
  { value: 0, label: t("invite.unlimited") },
]);

function randomCode(): string {
  const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
  const values = crypto.getRandomValues(new Uint8Array(8));
  const encoded = Array.from(values, (value) => alphabet[value % alphabet.length]).join("");
  return `OMX-${encoded.slice(0, 4)}-${encoded.slice(4)}`;
}

function generateCode(): void {
  code.value = randomCode();
  formError.value = "";
}

async function createInvitation(): Promise<void> {
  formError.value = "";
  const customCode = code.value.trim().toUpperCase();
  if (customCode && !/^[A-Z0-9][A-Z0-9_-]{3,47}$/.test(customCode)) {
    formError.value = t("invite.validation.code");
    return;
  }
  working.value = true;
  try {
    const invitation = await api.post<Invitation>("/api/v1/invitations", {
      code: customCode || undefined,
      label: label.value.trim(),
      maxUses: Number(maxUses.value),
      expiresAt: expiresAt.value ? new Date(expiresAt.value).toISOString() : undefined,
    });
    created.value = invitation;
    emit("created", invitation);
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}

async function copyCode(): Promise<void> {
  if (!created.value) return;
  try {
    await navigator.clipboard.writeText(created.value.code);
    copied.value = true;
    addToast(t("invite.toast.copied"), "success");
  } catch {
    addToast(t("invite.toast.clipboardUnavailable"), "danger");
  }
}
</script>

<template>
  <ModalShell :title="t('invite.title')" :eyebrow="t('invite.eyebrow')" size="small" @close="emit('close')">
    <div v-if="created" class="invite-success">
      <span class="invite-success__icon"><ShieldCheck :size="25" /></span>
      <h3>{{ t("invite.success.title") }}</h3>
      <p>{{ t("invite.success.body") }}</p>
      <button class="invite-code-display" type="button" @click="copyCode">
        <code>{{ created.code }}</code>
        <span><Check v-if="copied" :size="15" />{{ copied ? t("actions.copied") : t("actions.copy") }}<Copy v-if="!copied" :size="15" /></span>
      </button>
      <dl class="invite-success__meta">
        <div><dt>{{ t("invite.success.purpose") }}</dt><dd>{{ created.label || t("invite.emptyLabel") }}</dd></div>
        <div><dt>{{ t("invite.success.uses") }}</dt><dd>{{ created.maxUses === 0 ? t("invite.unlimited") : t("invite.useCount", { count: created.maxUses }) }}</dd></div>
        <div><dt>{{ t("invite.success.expires") }}</dt><dd>{{ created.expiresAt ? dateTime(created.expiresAt) : t("invite.neverExpires") }}</dd></div>
      </dl>
    </div>

    <form v-else class="invite-form" @submit.prevent="createInvitation">
      <div class="invite-form__intro">
        <span><KeyRound :size="18" /></span>
        <p>{{ t("invite.intro") }}</p>
      </div>
      <label>
        <span>{{ t("invite.customCode") }} <small>{{ t("invite.customCodeNote") }}</small></span>
        <div class="invite-code-input">
          <input v-model="code" autocomplete="off" autocapitalize="characters" maxlength="48" :placeholder="t('invite.placeholders.code')" />
          <button class="button button--soft button--compact" type="button" @click="generateCode"><RefreshCw :size="14" /> {{ t("invite.random") }}</button>
        </div>
      </label>
      <label>
        <span>{{ t("invite.purposeLabel") }}</span>
        <input v-model="label" maxlength="120" :placeholder="t('invite.placeholders.purpose')" />
      </label>
      <div class="invite-form__grid">
        <label>
          <span>{{ t("invite.maxUses") }}</span>
          <UiSelect v-model="maxUses" :options="maxUseOptions" :aria-label="t('invite.maxUses')" />
        </label>
        <label>
          <span>{{ t("invite.expiresAt") }} <small>{{ t("common.optional") }}</small></span>
          <UiDateTimePicker
            v-model="expiresAt"
            mode="datetime-local"
            clearable
            :aria-label="t('invite.expiresAt')"
          />
        </label>
      </div>
      <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
      <div class="invite-form__hint"><ShieldCheck :size="14" /> {{ t("invite.hint") }}</div>
    </form>

    <template #footer>
      <template v-if="created">
        <button class="button button--primary" type="button" @click="emit('close')">{{ t("actions.done") }}</button>
      </template>
      <template v-else>
        <button class="button button--quiet" type="button" :disabled="working" @click="emit('close')">{{ t("actions.cancel") }}</button>
        <button class="button button--primary" type="button" :disabled="working" @click="createInvitation">
          <LoaderCircle v-if="working" :size="16" class="spinning" />
          <KeyRound v-else :size="16" /> {{ working ? t("common.creating") : t("invite.create") }}
        </button>
      </template>
    </template>
  </ModalShell>
</template>
