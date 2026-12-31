<script setup lang="ts">
import { computed, reactive, shallowRef, watch } from "vue";
import { useI18n } from "vue-i18n";
import { LoaderCircle, RotateCcw, Save, ShieldBan, ShieldCheck } from "lucide-vue-next";
import { api } from "../api";
import { addToast, errorMessage } from "../workspace";
import type { SpamFilterSettings } from "../types";

const { t } = useI18n();
const props = defineProps<{ settings: SpamFilterSettings }>();
const emit = defineEmits<{ saved: [settings: SpamFilterSettings] }>();

const form = reactive({
  enabled: props.settings.enabled,
  blockedSenders: props.settings.blockedSenders.join("\n"),
  blockedKeywords: props.settings.blockedKeywords.join("\n"),
  allowedSenders: props.settings.allowedSenders.join("\n"),
});
const saving = shallowRef(false);

function syncForm(settings: SpamFilterSettings): void {
  form.enabled = settings.enabled;
  form.blockedSenders = settings.blockedSenders.join("\n");
  form.blockedKeywords = settings.blockedKeywords.join("\n");
  form.allowedSenders = settings.allowedSenders.join("\n");
}

function parseRules(value: string, allowComma: boolean): string[] {
  const parts = allowComma ? value.split(/[\n,]+/) : value.split(/\n+/);
  return [...new Set(parts.map((item) => item.trim()).filter(Boolean))];
}

const draft = computed<SpamFilterSettings>(() => ({
  enabled: form.enabled,
  blockedSenders: parseRules(form.blockedSenders, true),
  blockedKeywords: parseRules(form.blockedKeywords, false),
  allowedSenders: parseRules(form.allowedSenders, true),
}));
const dirty = computed(() => JSON.stringify(draft.value) !== JSON.stringify(props.settings));
const blockedCount = computed(() => parseRules(form.blockedSenders, true).length);
const keywordCount = computed(() => parseRules(form.blockedKeywords, false).length);
const allowedCount = computed(() => parseRules(form.allowedSenders, true).length);

watch(
  () => props.settings,
  (settings) => syncForm(settings),
  { deep: true },
);

function resetForm(): void {
  syncForm(props.settings);
}

async function save(): Promise<void> {
  if (saving.value || !dirty.value) return;
  saving.value = true;
  try {
    const saved = await api.put<SpamFilterSettings>("/api/v1/mail/spam-filter", draft.value);
    emit("saved", saved);
    syncForm(saved);
    addToast(t("settings.spam.toast.saved"), "success");
  } catch (error) {
    addToast(errorMessage(error), "danger");
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <section class="spam-filter" :aria-label="t('settings.spam.title')">
    <button
      class="spam-filter__toggle"
      type="button"
      role="switch"
      :aria-checked="form.enabled"
      :aria-label="t('settings.spam.enableTitle')"
      @click="form.enabled = !form.enabled"
    >
      <span class="spam-filter__icon"><ShieldBan :size="20" /></span>
      <span class="spam-filter__toggle-copy">
        <strong>{{ t("settings.spam.enableTitle") }}</strong>
        <small>{{ t("settings.spam.enableBody") }}</small>
      </span>
      <span class="spam-filter__state" :class="{ 'is-enabled': form.enabled }">
        <i></i>
        {{ form.enabled ? t("settings.spam.statusOn") : t("settings.spam.statusOff") }}
      </span>
    </button>

    <div class="spam-filter__fields" :class="{ 'is-paused': !form.enabled }">
      <label class="spam-filter__field" for="spam-blocked-senders">
        <span class="spam-filter__label">
          <strong>{{ t("settings.spam.blockedSenders.title") }}</strong>
          <small>{{ t("settings.spam.ruleCount", { count: blockedCount }) }}</small>
        </span>
        <textarea
          id="spam-blocked-senders"
          v-model="form.blockedSenders"
          rows="4"
          spellcheck="false"
          :placeholder="t('settings.spam.blockedSenders.placeholder')"
        ></textarea>
        <span class="spam-filter__help">{{ t("settings.spam.blockedSenders.help") }}</span>
      </label>

      <label class="spam-filter__field" for="spam-blocked-keywords">
        <span class="spam-filter__label">
          <strong>{{ t("settings.spam.keywords.title") }}</strong>
          <small>{{ t("settings.spam.ruleCount", { count: keywordCount }) }}</small>
        </span>
        <textarea
          id="spam-blocked-keywords"
          v-model="form.blockedKeywords"
          rows="4"
          :placeholder="t('settings.spam.keywords.placeholder')"
        ></textarea>
        <span class="spam-filter__help">{{ t("settings.spam.keywords.help") }}</span>
      </label>

      <label class="spam-filter__field spam-filter__field--wide" for="spam-allowed-senders">
        <span class="spam-filter__label">
          <strong>{{ t("settings.spam.allowedSenders.title") }}</strong>
          <small>{{ t("settings.spam.ruleCount", { count: allowedCount }) }}</small>
        </span>
        <textarea
          id="spam-allowed-senders"
          v-model="form.allowedSenders"
          rows="3"
          spellcheck="false"
          :placeholder="t('settings.spam.allowedSenders.placeholder')"
        ></textarea>
        <span class="spam-filter__help">{{ t("settings.spam.allowedSenders.help") }}</span>
      </label>
    </div>

    <div class="spam-filter__footer">
      <p><ShieldCheck :size="16" /> {{ t("settings.spam.privacy") }}</p>
      <div class="spam-filter__actions">
        <button class="button button--ghost button--compact" type="button" :disabled="saving || !dirty" @click="resetForm">
          <RotateCcw :size="15" /> {{ t("settings.spam.reset") }}
        </button>
        <button class="button button--primary button--compact" type="button" :disabled="saving || !dirty" @click="save">
          <LoaderCircle v-if="saving" class="spinning" :size="15" />
          <Save v-else :size="15" />
          {{ saving ? t("settings.spam.saving") : t("settings.spam.save") }}
        </button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.spam-filter {
  display: grid;
  gap: 18px;
  width: 100%;
  max-width: 920px;
}

.spam-filter__toggle {
  width: 100%;
  display: grid;
  grid-template-columns: 42px minmax(0, 1fr) auto;
  align-items: center;
  gap: 12px;
  padding: 14px 0;
  border: 0;
  border-bottom: 1px solid var(--line);
  color: var(--ink);
  background: transparent;
  text-align: start;
}

.spam-filter__icon {
  width: 40px;
  height: 40px;
  display: grid;
  place-items: center;
  border-radius: var(--radius);
  color: var(--blue);
  background: var(--blue-soft);
}

.spam-filter__toggle-copy {
  min-width: 0;
}

.spam-filter__toggle-copy strong,
.spam-filter__toggle-copy small {
  display: block;
}

.spam-filter__toggle-copy strong,
.spam-filter__label strong {
  color: var(--ink);
  font-size: 12px;
  font-weight: 650;
}

.spam-filter__toggle-copy small,
.spam-filter__label small,
.spam-filter__help {
  color: var(--muted);
  font-size: 10.5px;
  line-height: 1.5;
}

.spam-filter__toggle-copy small {
  margin-top: 2px;
}

.spam-filter__state {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 9px;
  border-radius: var(--radius-pill);
  color: var(--muted);
  background: var(--surface);
  font-size: 10px;
  font-weight: 650;
  white-space: nowrap;
}

.spam-filter__state i {
  width: 7px;
  height: 7px;
  border-radius: var(--radius-round);
  background: var(--faint);
}

.spam-filter__state.is-enabled {
  color: var(--green);
  background: var(--green-soft);
}

.spam-filter__state.is-enabled i {
  background: var(--green);
}

.spam-filter__fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px 18px;
  transition: opacity 180ms ease;
}

.spam-filter__fields.is-paused {
  opacity: 0.68;
}

.spam-filter__field {
  min-width: 0;
  display: grid;
  gap: 7px;
}

.spam-filter__field--wide {
  grid-column: 1 / -1;
}

.spam-filter__label {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
}

.spam-filter__label small {
  white-space: nowrap;
}

.spam-filter__field textarea {
  width: 100%;
  min-height: 104px;
  padding: 10px 11px;
  resize: vertical;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-sm);
  outline: 0;
  color: var(--ink);
  background: var(--surface-solid);
  font: 11px/1.55 var(--font-ui);
  transition:
    border-color 140ms ease,
    box-shadow 140ms ease;
}

.spam-filter__field--wide textarea {
  min-height: 82px;
}

.spam-filter__field textarea::placeholder {
  color: var(--faint);
}

.spam-filter__field textarea:focus-visible {
  border-color: var(--blue);
  box-shadow: var(--focus-ring);
}

.spam-filter__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding-top: 2px;
}

.spam-filter__footer p {
  max-width: 540px;
  display: flex;
  align-items: flex-start;
  gap: 7px;
  margin: 0;
  color: var(--muted);
  font-size: 10.5px;
  line-height: 1.55;
}

.spam-filter__footer p svg {
  flex: 0 0 auto;
  margin-top: 1px;
  color: var(--green);
}

.spam-filter__actions {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
  gap: var(--ui-action-gap);
}

@media (max-width: 720px) {
  .spam-filter__toggle {
    grid-template-columns: 40px minmax(0, 1fr);
  }

  .spam-filter__state {
    grid-column: 2;
    justify-self: start;
  }

  .spam-filter__fields {
    grid-template-columns: minmax(0, 1fr);
  }

  .spam-filter__field--wide {
    grid-column: auto;
  }

  .spam-filter__footer {
    align-items: stretch;
    flex-direction: column;
  }

  .spam-filter__actions {
    justify-content: flex-end;
  }
}
</style>
