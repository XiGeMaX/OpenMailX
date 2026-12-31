<script setup lang="ts">
import { computed, ref } from "vue";
import { useI18n } from "vue-i18n";
import {
  Check,
  CircleAlert,
  Eye,
  EyeOff,
  ImagePlus,
  KeyRound,
  LoaderCircle,
  Save,
  UserRound,
} from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import UiSelect from "./UiSelect.vue";
import {
  AVATAR_PRESETS,
  avatarImageSource,
  avatarPresetIcon,
  avatarPresetValue,
} from "../avatars";
import { api } from "../api";
import { addToast, errorMessage, state } from "../workspace";
import type {
  UpdateUserInput,
  User,
  UserRole,
  UserStatus,
} from "../types";

const props = defineProps<{
  user: User;
  mode: "profile" | "password";
}>();
const emit = defineEmits<{ close: []; updated: [user: User] }>();
const { t } = useI18n();

const name = ref(props.user.name);
const username = ref(props.user.username);
const avatar = ref(props.user.avatar ?? "");
const avatarInput = ref<HTMLInputElement | null>(null);
const role = ref<UserRole>(props.user.role);
const active = ref(props.user.status === "active");
const password = ref("");
const confirmPassword = ref("");
const showPassword = ref(false);
const saving = ref(false);
const formError = ref("");

const avatarImage = computed(() => avatarImageSource(avatar.value));
const avatarIcon = computed(() => avatarPresetIcon(avatar.value));
const avatarInitial = computed(
  () => (name.value.trim().slice(0, 1) || props.user.name.slice(0, 1) || "?").toUpperCase(),
);
const isSelf = computed(() => props.user.id === state.currentUser?.id);
const canEditAccess = computed(() => !isSelf.value);
const roleOptions = computed(() => [
  { value: "user" as const, label: t("settings.people.member") },
  { value: "admin" as const, label: t("settings.people.admin") },
]);
const profileDirty = computed(
  () =>
    name.value.trim() !== props.user.name ||
    username.value.trim() !== props.user.username ||
    avatar.value !== (props.user.avatar ?? "") ||
    (canEditAccess.value && role.value !== props.user.role) ||
    (canEditAccess.value &&
      (active.value ? "active" : "disabled") !== props.user.status),
);
const canSave = computed(
  () =>
    !saving.value &&
    (props.mode === "profile"
      ? profileDirty.value
      : Boolean(password.value || confirmPassword.value)),
);

function validateProfile(): string {
  if (!name.value.trim() || Array.from(name.value.trim()).length > 120) {
    return t("settings.people.validation.name");
  }
  if (!/^[\p{L}\p{N}][\p{L}\p{N}._-]{1,31}$/u.test(username.value.trim())) {
    return t("settings.people.validation.username");
  }
  return "";
}

function validatePassword(): string {
  if (
    Array.from(password.value).length < 6 ||
    new TextEncoder().encode(password.value).length > 72
  ) {
    return t("settings.people.validation.password");
  }
  if (password.value !== confirmPassword.value) {
    return t("settings.people.validation.passwordMismatch");
  }
  return "";
}

function chooseAvatarPreset(id: string): void {
  avatar.value = avatarPresetValue(id);
}

function resizeAvatar(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const image = new Image();
    image.onload = () => {
      URL.revokeObjectURL(url);
      const edge = 96;
      const canvas = document.createElement("canvas");
      canvas.width = edge;
      canvas.height = edge;
      const context = canvas.getContext("2d");
      if (!context) {
        reject(new Error("canvas unavailable"));
        return;
      }
      const scale = Math.max(edge / image.width, edge / image.height);
      const width = image.width * scale;
      const height = image.height * scale;
      context.drawImage(image, (edge - width) / 2, (edge - height) / 2, width, height);
      resolve(canvas.toDataURL("image/png"));
    };
    image.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error("image could not be decoded"));
    };
    image.src = url;
  });
}

async function onAvatarFile(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  if (!["image/png", "image/jpeg", "image/webp"].includes(file.type)) {
    formError.value = t("settings.people.avatarInvalid");
    return;
  }
  try {
    avatar.value = await resizeAvatar(file);
    formError.value = "";
  } catch {
    formError.value = t("settings.people.avatarInvalid");
  }
}

async function save(): Promise<void> {
  if (saving.value) return;
  formError.value = "";
  const validationError =
    props.mode === "profile" ? validateProfile() : validatePassword();
  if (validationError) {
    formError.value = validationError;
    return;
  }
  const payload: UpdateUserInput = {};
  if (props.mode === "profile") {
    if (name.value.trim() !== props.user.name) payload.name = name.value.trim();
    if (username.value.trim() !== props.user.username) {
      payload.username = username.value.trim();
    }
    if (canEditAccess.value && role.value !== props.user.role) {
      payload.role = role.value;
    }
    const status: UserStatus = active.value ? "active" : "disabled";
    if (canEditAccess.value && status !== props.user.status) {
      payload.status = status;
    }
    if (avatar.value !== (props.user.avatar ?? "")) {
      payload.avatar = avatar.value;
    }
  } else {
    payload.password = password.value;
  }
  if (Object.keys(payload).length === 0) return;

  saving.value = true;
  try {
    const updated = await api.patch<User>(
      `/api/v1/users/${encodeURIComponent(props.user.id)}`,
      payload,
    );
    addToast(
      t(
        props.mode === "password"
          ? "settings.people.toast.passwordUpdated"
          : "settings.people.toast.userUpdated",
        { name: updated.name },
      ),
      "success",
    );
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
    :title="
      t(
        mode === 'password'
          ? 'settings.people.passwordTitle'
          : 'settings.people.editTitle',
      )
    "
    :eyebrow="t('settings.people.editEyebrow')"
    size="small"
    @close="emit('close')"
  >
    <form class="invite-form member-form" @submit.prevent="save">
      <div class="invite-form__intro">
        <span>
          <KeyRound v-if="mode === 'password'" :size="18" />
          <UserRound v-else :size="18" />
        </span>
        <p>
          {{
            t(
              mode === "password"
                ? "settings.people.passwordDescription"
                : "settings.people.editDescription",
            )
          }}
        </p>
      </div>

      <template v-if="mode === 'profile'">
        <div class="member-avatar-field">
          <span class="member-avatar-field__label">{{ t("settings.people.avatar") }}</span>
          <div class="member-avatar-field__row">
            <span class="member-avatar member-avatar-field__preview">
              <img v-if="avatarImage" :src="avatarImage" alt="" />
              <component :is="avatarIcon" v-else-if="avatarIcon" :size="20" />
              <template v-else>{{ avatarInitial }}</template>
            </span>
            <div class="member-avatar-field__controls">
              <div
                class="member-avatar-presets"
                role="radiogroup"
                :aria-label="t('settings.people.avatarPresetsLabel')"
              >
                <button
                  v-for="preset in AVATAR_PRESETS"
                  :key="preset.id"
                  class="member-avatar-preset"
                  :class="{ 'is-selected': avatar === avatarPresetValue(preset.id) }"
                  type="button"
                  role="radio"
                  :aria-checked="avatar === avatarPresetValue(preset.id)"
                  :aria-label="t(`settings.people.avatarPresets.${preset.id}`)"
                  :title="t(`settings.people.avatarPresets.${preset.id}`)"
                  :disabled="saving"
                  @click="chooseAvatarPreset(preset.id)"
                >
                  <component :is="preset.icon" :size="16" />
                  <Check v-if="avatar === avatarPresetValue(preset.id)" :size="11" />
                </button>
              </div>
              <div class="member-avatar-field__actions">
                <button
                  class="button button--soft button--compact"
                  type="button"
                  :disabled="saving"
                  @click="avatarInput?.click()"
                >
                  <ImagePlus :size="14" /> {{ t("settings.people.avatarUpload") }}
                </button>
                <button
                  v-if="avatar"
                  class="button button--ghost button--compact"
                  type="button"
                  :disabled="saving"
                  @click="avatar = ''"
                >
                  {{ t("settings.people.avatarReset") }}
                </button>
              </div>
            </div>
          </div>
          <small class="member-avatar-field__hint">{{ t("settings.people.avatarHint") }}</small>
          <input
            ref="avatarInput"
            class="sr-only"
            type="file"
            accept="image/png,image/jpeg,image/webp"
            tabindex="-1"
            aria-hidden="true"
            @change="onAvatarFile"
          />
        </div>

        <div class="member-form__grid">
          <label>
            <span>{{ t("settings.people.name") }}</span>
            <input
              v-model="name"
              type="text"
              maxlength="120"
              autocomplete="off"
              :disabled="saving"
            />
          </label>
          <label>
            <span>{{ t("settings.people.username") }}</span>
            <input
              v-model="username"
              type="text"
              maxlength="32"
              autocomplete="off"
              autocapitalize="none"
              spellcheck="false"
              :disabled="saving"
            />
          </label>
        </div>

        <label>
          <span>{{ t("settings.people.role") }}</span>
          <UiSelect
            v-model="role"
            :options="roleOptions"
            :disabled="!canEditAccess || saving"
            :aria-label="t('settings.people.role')"
          />
        </label>

        <label class="ai-enable-toggle member-form__toggle">
          <span>
            <strong>
              {{
                active
                  ? t("settings.people.accountEnabled")
                  : t("settings.people.accountDisabled")
              }}
            </strong>
            <small>{{ t("settings.people.accountControlNote") }}</small>
          </span>
          <input
            v-model="active"
            type="checkbox"
            :disabled="!canEditAccess || saving"
          />
          <i aria-hidden="true"></i>
        </label>

        <p v-if="isSelf" class="member-form__note">
          <CircleAlert :size="14" /> {{ t("settings.people.selfProtection") }}
        </p>
      </template>

      <template v-else>
        <label>
          <span>{{ t("settings.people.newPassword") }}</span>
          <span class="password-control">
            <input
              v-model="password"
              :type="showPassword ? 'text' : 'password'"
              minlength="6"
              maxlength="72"
              autocomplete="new-password"
              :disabled="saving"
            />
            <button
              type="button"
              :aria-label="
                showPassword
                  ? t('settings.people.hidePassword')
                  : t('settings.people.showPassword')
              "
              @click="showPassword = !showPassword"
            >
              <EyeOff v-if="showPassword" :size="16" />
              <Eye v-else :size="16" />
            </button>
          </span>
        </label>
        <label>
          <span>{{ t("settings.people.confirmPassword") }}</span>
          <input
            v-model="confirmPassword"
            :type="showPassword ? 'text' : 'password'"
            minlength="6"
            maxlength="72"
            autocomplete="new-password"
            :disabled="saving"
          />
        </label>
        <p class="member-form__note">
          <CircleAlert :size="14" /> {{ t("settings.people.passwordNote") }}
        </p>
      </template>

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
        {{ saving ? t("settings.people.saving") : t("settings.people.saveChanges") }}
      </button>
    </template>
  </ModalShell>
</template>
