<script setup lang="ts">
import { computed, ref } from "vue";
import { LockKeyhole } from "lucide-vue-next";
import { useI18n } from "vue-i18n";
import {
  advanceLogoLockGesture,
  logoLockEnabled,
  logoLockGestureArmed,
} from "../lockPreferences";
import { addToast, errorMessage, lockPIN, state } from "../workspace";

const { t } = useI18n();
const locking = ref(false);
const interactionEnabled = computed(
  () =>
    logoLockEnabled.value &&
    state.pinConfigured &&
    !!state.currentUser &&
    !state.pinLocked,
);

async function handleClick(event: MouseEvent): Promise<void> {
  if (!interactionEnabled.value || locking.value) return;
  event.preventDefault();
  event.stopPropagation();

  if (!advanceLogoLockGesture()) return;

  locking.value = true;
  try {
    await lockPIN();
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    locking.value = false;
  }
}

const label = computed(() =>
  logoLockGestureArmed.value
    ? t("settings.security.logoLock.armedLabel")
    : t("settings.security.logoLock.actionLabel"),
);
</script>

<template>
  <button
    type="button"
    class="brand-lock-mark"
    :class="{
      'is-interactive': interactionEnabled,
      'is-armed': logoLockGestureArmed,
      'is-locking': locking,
      'is-mail-syncing': state.mailSyncPhase === 'syncing',
      'is-mail-sync-success': state.mailSyncPhase === 'success',
      'is-mail-sync-error': state.mailSyncPhase === 'error',
    }"
    :disabled="!interactionEnabled"
    :aria-busy="state.mailSyncPhase === 'syncing'"
    :aria-label="interactionEnabled ? label : undefined"
    :title="interactionEnabled ? label : undefined"
    @click="handleClick"
  >
    <span class="brand__mark brand-lock-mark__brand"></span>
    <LockKeyhole class="brand-lock-mark__lock" :size="22" :stroke-width="2.2" />
  </button>
</template>
