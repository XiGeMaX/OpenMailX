<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { useI18n } from "vue-i18n";
import { Check, CheckCircle2, Code2, Copy, KeyRound, TerminalSquare } from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import { api, copyText } from "../api";
import { addToast, errorMessage, reloadSettings, state } from "../workspace";
import type { ApiToken } from "../types";

const { t } = useI18n();
interface TokenSecret {
  tokenRecord: ApiToken;
  value: string;
}

const props = withDefaults(defineProps<{ apiBaseURL?: string }>(), { apiBaseURL: "" });
const emit = defineEmits<{ close: [] }>();
const requestBaseURL = computed(() => props.apiBaseURL || api.baseUrl());
const step = ref<"configure" | "secret">("configure");
const working = ref(false);
const copied = ref(false);
const formError = ref("");
const created = ref<TokenSecret | null>(null);
const form = reactive({ name: "", scopes: ["mail.read"] as string[], accountIds: [] as string[] });
const scopeGroups = computed(() => [
  { label: t("token.scopeGroups.mail"), scopes: [["mail.read", t("token.scopes.mailRead")], ["mail.create", t("token.scopes.mailCreate")], ["mail.write", t("token.scopes.mailWrite")], ["mail.send", t("token.scopes.mailSend")]] },
  { label: t("token.scopeGroups.calendar"), scopes: [["calendar.read", t("token.scopes.calendarRead")], ["calendar.create", t("token.scopes.calendarCreate")], ["calendar.write", t("token.scopes.calendarWrite")], ["calendar.invite", t("token.scopes.calendarInvite")]] },
  { label: t("token.scopeGroups.contactsTasks"), scopes: [["contacts.read", t("token.scopes.contactsRead")], ["contacts.create", t("token.scopes.contactsCreate")], ["contacts.write", t("token.scopes.contactsWrite")], ["tasks.read", t("token.scopes.tasksRead")], ["tasks.create", t("token.scopes.tasksCreate")], ["tasks.write", t("token.scopes.tasksWrite")]] },
  { label: t("token.scopeGroups.admin"), scopes: [["settings.write", t("token.scopes.settingsWrite")]] },
]);
const valid = computed(() => form.name.trim() && form.scopes.length > 0);

function toggleScope(scope: string): void {
  const index = form.scopes.indexOf(scope);
  if (index >= 0) form.scopes.splice(index, 1);
  else form.scopes.push(scope);
}

async function create(): Promise<void> {
  if (!valid.value) return;
  working.value = true;
  formError.value = "";
  try {
    created.value = await api.post<TokenSecret>("/api/v1/api-tokens", {
      name: form.name.trim(),
      scopes: form.scopes,
      accountIds: form.accountIds,
    });
    await reloadSettings();
    step.value = "secret";
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}

async function copy(): Promise<void> {
  if (!created.value) return;
  try {
    await copyText(created.value.value);
    copied.value = true;
    addToast(t("token.toast.copied"), "success");
  } catch {
    formError.value = t("token.toast.clipboardUnavailable");
  }
}
</script>

<template>
  <ModalShell :title="step === 'secret' ? t('token.titleCreated') : t('token.titleCreate')" :eyebrow="t('token.eyebrow')" @close="emit('close')">
    <template v-if="step === 'configure'">
      <form class="stack-form" @submit.prevent="create">
        <label class="field field--prominent"><span>{{ t("token.name") }}</span><input v-model="form.name" autofocus :placeholder="t('token.namePlaceholder')" /></label>
        <div class="scope-groups">
          <section v-for="group in scopeGroups" :key="group.label">
            <h3>{{ group.label }}</h3>
            <div>
              <button v-for="[scope, label] in group.scopes" :key="scope" class="scope-option" :class="{ 'is-selected': form.scopes.includes(scope) }" type="button" @click="toggleScope(scope)">
                <span class="fake-check"><Check v-if="form.scopes.includes(scope)" :size="12" /></span>
                <span><strong>{{ label }}</strong><code>{{ scope }}</code></span>
              </button>
            </div>
          </section>
        </div>
        <div class="inline-notice"><Code2 :size="18" /><p>{{ t("token.accountNotice") }}</p></div>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" @click="emit('close')">{{ t("actions.cancel") }}</button>
          <button class="button button--primary" type="submit" :disabled="working || !valid"><KeyRound :size="16" /> {{ working ? t("token.generating") : t("token.generate") }}</button>
        </div>
      </form>
    </template>
    <template v-else>
      <div class="secret-step">
        <div class="secret-step__success"><span><CheckCircle2 :size="26" /></span><h3>{{ t("token.secretTitle", { name: created?.tokenRecord.name }) }}</h3><p>{{ t("token.secretDescription") }}</p></div>
        <div class="token-reveal">
          <div class="token-reveal__top"><span><KeyRound :size="16" /> {{ t("token.restToken") }}</span><span>{{ t("token.scopeCount", { count: created?.tokenRecord.scopes.length ?? 0 }) }}</span></div>
          <code>{{ created?.value }}</code>
          <button class="button button--soft button--compact" type="button" @click="copy"><Check v-if="copied" :size="15" /><Copy v-else :size="15" /> {{ copied ? t("actions.copied") : t("token.copy") }}</button>
        </div>
        <div class="endpoint-card">
          <span>{{ t("token.quickTest") }}</span>
          <code>curl -H "Authorization: Bearer {{ created?.value?.slice(0, 18) }}…" "{{ requestBaseURL }}/api/v1/bootstrap"</code>
        </div>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions"><button class="button button--primary" type="button" @click="emit('close')">{{ t("token.savedClose") }}</button></div>
      </div>
    </template>
  </ModalShell>
</template>
