<script setup lang="ts">
import { CheckCircle2, CircleAlert, Info, X } from "lucide-vue-next";
import { useI18n } from "vue-i18n";
import { dismissToast, state } from "../workspace";

const { t } = useI18n();
</script>

<template>
  <Teleport to="body">
    <div class="toast-viewport" aria-live="polite" aria-atomic="false">
      <TransitionGroup name="toast">
        <div
          v-for="toast in state.toasts"
          :key="toast.id"
          class="toast"
          :class="`toast--${toast.tone}`"
          role="status"
        >
          <CheckCircle2 v-if="toast.tone === 'success'" :size="17" />
          <CircleAlert v-else-if="toast.tone === 'danger'" :size="17" />
          <Info v-else :size="17" />
          <span class="toast__message">{{ toast.message }}</span>
          <button
            v-if="toast.actionLabel && toast.action"
            class="toast__action"
            type="button"
            @click="toast.action?.(); dismissToast(toast.id)"
          >
            {{ toast.actionLabel }}
          </button>
          <button class="icon-button icon-button--quiet toast__close" type="button" :aria-label="t('actions.closeNotification')" @click="dismissToast(toast.id)">
            <X :size="15" />
          </button>
        </div>
      </TransitionGroup>
    </div>
  </Teleport>
</template>
