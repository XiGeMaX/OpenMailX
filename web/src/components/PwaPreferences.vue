<script setup lang="ts">
import { computed, ref } from "vue";
import { CheckCircle2, Download, LoaderCircle } from "lucide-vue-next";
import { useI18n } from "vue-i18n";
import { CAPABILITY_IDS, capabilityAvailable } from "../capabilities";
import { installPwa, pwaCanInstall, pwaInstalled, pwaManualInstall } from "../pwa";
import { state } from "../workspace";

const { t } = useI18n();
const installing = ref(false);
const pwaInstallAvailable = computed(() =>
  capabilityAvailable(state.bootstrap.capabilities, CAPABILITY_IDS.webPWAInstall),
);

async function beginInstall(): Promise<void> {
  if (installing.value || !pwaInstallAvailable.value) return;
  installing.value = true;
  try {
    await installPwa();
  } finally {
    installing.value = false;
  }
}
</script>

<template>
  <section
    v-if="pwaInstallAvailable && (pwaInstalled || pwaCanInstall || pwaManualInstall)"
    class="appearance-section pwa-install"
  >
    <div class="appearance-section__heading">
      <div>
        <h3>{{ t(pwaInstalled ? "pwa.installedTitle" : "pwa.installTitle") }}</h3>
        <p>{{ t(pwaInstalled ? "pwa.installedNote" : pwaManualInstall ? "pwa.iosInstallNote" : "pwa.installNote") }}</p>
      </div>
      <span v-if="pwaInstalled" class="pwa-install__state" aria-hidden="true">
        <CheckCircle2 :size="18" />
      </span>
    </div>
    <button
      v-if="pwaCanInstall"
      class="button button--primary button--compact pwa-install__action"
      type="button"
      :disabled="installing"
      :aria-busy="installing"
      @click="beginInstall"
    >
      <LoaderCircle v-if="installing" :size="16" class="spinning" />
      <Download v-else :size="16" />
      {{ t(installing ? "pwa.installing" : "pwa.installAction") }}
    </button>
  </section>
</template>

<style scoped>
.pwa-install__state {
  width: 34px;
  height: 34px;
  display: grid;
  place-items: center;
  flex: 0 0 auto;
  border-radius: var(--radius-sm);
  color: var(--green);
  background: var(--green-soft);
}

.pwa-install__action {
  margin-top: 14px;
}
</style>
