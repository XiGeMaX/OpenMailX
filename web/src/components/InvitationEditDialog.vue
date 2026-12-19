<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  CalendarClock,
  KeyRound,
  LoaderCircle,
  Save,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import UiDateTimePicker from "./UiDateTimePicker.vue";
import UiSelect from "./UiSelect.vue";
import { api } from "../api";
import { addToast, errorMessage } from "../workspace";
import type { Invitation, UpdateInvitationInput } from "../types";

const props = defineProps<{ invitation: Invitation }>();
const emit = defineEmits<{ close: []; updated: [invitation: Invitation] }>();
const { t } = useI18n();

function toLocalDateTime(value?: string): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60_000);
  return local.toISOString().slice(0, 16);
}

const initialExpiry = toLocalDateTime(props.invitation.expiresAt);
const label = ref(props.invitation.label);
const maxUses = ref(props.invitation.maxUses);
const expiresAt = ref(initialExpiry);
const saving = ref(false);
const formError = ref("");
const maxUseOptions = computed(() => {
  const values = Array.from(
    new Set([0, 1, 5, 10, 25, 100, props.invitation.maxUses]),
  ).sort((left, right) => {
    if (left === 0) return 1;
    if (right === 0) return -1;
    return left - right;
  });
  return values.map((value) => ({
    value,
    label:
      value === 0
        ? t("invite.unlimited")
        : t("invite.useCount", { count: value }),
  }));
});
const maxUsesValid = computed(
  () =>
    Number.isInteger(maxUses.value) &&
    maxUses.value >= 0 &&
    maxUses.value <= 100 &&
    (maxUses.value === 0 || maxUses.value >= props.invitation.usedCount),
);
const dirty = computed(
  () =>
    label.value.trim() !== props.invitation.label ||
    maxUses.value !== props.invitation.maxUses ||
    expiresAt.value !== initialExpiry,
);
const canSave = computed(
  () => !saving.value && dirty.value && maxUsesValid.value,
);

function validate(): string {
  if (Array.from(label.value.trim()).length > 120) {
    return t("invite.editValidation.label");
  }
  if (!maxUsesValid.value) {
    return t("invite.editValidation.maxUses", {
      used: props.invitation.usedCount,
    });
  }
  if (expiresAt.value !== initialExpiry && expiresAt.value) {
    const expiryTime = new Date(expiresAt.value).getTime();
    if (Number.isNaN(expiryTime) || expiryTime <= Date.now()) {
      return t("settings.people.inviteFutureExpiry");
    }
  }
  return "";
}

async function save(): Promise<void> {
  if (saving.value) return;
  formError.value = "";
  const validationError = validate();
  if (validationError) {
    formError.value = validationError;
    return;
  }
  const payload: UpdateInvitationInput = {};
  if (label.value.trim() !== props.invitation.label) {
    payload.label = label.value.trim();
  }
  if (maxUses.value !== props.invitation.maxUses) {
    payload.maxUses = Number(maxUses.value);
  }
  if (expiresAt.value !== initialExpiry) {
    if (expiresAt.value) {
      payload.expiresAt = new Date(expiresAt.value).toISOString();
    } else {
      payload.clearExpiresAt = true;
    }
  }
  if (Object.keys(payload).length === 0) return;

  saving.value = true;
  try {
    const updated = await api.patch<Invitation>(
      `/api/v1/invitations/${encodeURIComponent(props.invitation.id)}`,
      payload,
    );
    addToast(t("invite.editToast"), "success");
    emit("updated", updated);
    emit("close");
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <ModalShell
    :title="t('invite.editTitle')"
    :eyebrow="t('invite.editEyebrow')"
    size="small"
    @close="emit('close')"
  >
    <form class="invite-form invitation-edit-form" @submit.prevent="save">
      <div class="invite-form__intro">
        <span><CalendarClock :size="18" /></span>
        <p>{{ t("invite.editDescription") }}</p>
      </div>

      <div class="invitation-edit-form__code">
        <span>{{ t("invite.editCode") }}</span>
        <code><KeyRound :size="14" /> {{ invitation.code }}</code>
      </div>

      <label>
        <span>{{ t("invite.purposeLabel") }}</span>
        <input
          v-model="label"
          maxlength="120"
          :placeholder="t('invite.placeholders.purpose')"
          :disabled="saving"
        />
      </label>

      <div class="invite-form__grid">
        <label>
          <span>{{ t("invite.maxUses") }}</span>
          <UiSelect
            v-model="maxUses"
            :options="maxUseOptions"
            :disabled="saving"
            :aria-label="t('invite.maxUses')"
          />
          <small :class="{ 'invitation-edit-form__invalid': !maxUsesValid }">
            {{
              maxUsesValid
                ? t("invite.usedCount", { count: invitation.usedCount })
                : t("invite.editValidation.maxUses", {
                    used: invitation.usedCount,
                  })
            }}
          </small>
        </label>
        <label>
          <span>{{ t("invite.expiresAt") }}</span>
          <UiDateTimePicker
            v-model="expiresAt"
            mode="datetime-local"
            clearable
            :disabled="saving"
            :aria-label="t('invite.expiresAt')"
          />
        </label>
      </div>

      <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
    </form>

    <template #footer>
      <button
        class="button button--quiet"
        type="button"
        :disabled="saving"
        @click="emit('close')"
      >
        {{ t("actions.cancel") }}
      </button>
      <button
        class="button button--primary"
        type="button"
        :disabled="!canSave"
        @click="save"
      >
        <LoaderCircle v-if="saving" class="spinning" :size="16" />
        <Save v-else :size="16" />
        {{ saving ? t("settings.people.saving") : t("invite.saveChanges") }}
      </button>
    </template>
  </ModalShell>
</template>
