<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { Check, CheckCircle2, Code2, Copy, KeyRound, TerminalSquare } from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import { api } from "../api";
import { addToast, errorMessage, reloadSettings, state } from "../workspace";
import type { ApiToken } from "../types";

interface TokenSecret {
  tokenRecord: ApiToken;
  value: string;
}

const emit = defineEmits<{ close: [] }>();
const step = ref<"configure" | "secret">("configure");
const working = ref(false);
const copied = ref(false);
const formError = ref("");
const created = ref<TokenSecret | null>(null);
const form = reactive({ name: "", scopes: ["mail.read"] as string[], accountIds: [] as string[] });
const scopeGroups = [
  { label: "邮件", scopes: [["mail.read", "读取邮件"], ["mail.create", "创建草稿"], ["mail.write", "移动、标记与修改"], ["mail.send", "发送邮件"]] },
  { label: "日历", scopes: [["calendar.read", "读取日程"], ["calendar.create", "创建日程"], ["calendar.write", "修改与删除"], ["calendar.invite", "邀请参与者"]] },
  { label: "联系人与任务", scopes: [["contacts.read", "读取联系人"], ["contacts.create", "新增联系人"], ["contacts.write", "修改与删除联系人"], ["tasks.read", "读取任务"], ["tasks.create", "新增任务"], ["tasks.write", "完成、修改与删除任务"]] },
  { label: "管理与备份", scopes: [["settings.write", "修改应用设置"], ["backup.write", "创建或管理备份"]] },
];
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
    await navigator.clipboard.writeText(created.value.value);
    copied.value = true;
    addToast("REST 令牌已复制。", "success");
  } catch {
    formError.value = "无法访问剪贴板，请手动复制令牌。";
  }
}
</script>

<template>
  <ModalShell :title="step === 'secret' ? 'REST 令牌已生成' : '生成 REST 令牌'" eyebrow="API TOKEN" @close="emit('close')">
    <template v-if="step === 'configure'">
      <form class="stack-form" @submit.prevent="create">
        <label class="field field--prominent"><span>令牌名称</span><input v-model="form.name" autofocus placeholder="Home automation / Scripts" /></label>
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
        <div class="inline-notice"><Code2 :size="18" /><p>未选择账户时，令牌仅能访问当前已有账户。令牌不会继承之后新增账户的权限。</p></div>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions">
          <button class="button button--ghost" type="button" @click="emit('close')">取消</button>
          <button class="button button--primary" type="submit" :disabled="working || !valid"><KeyRound :size="16" /> {{ working ? "正在生成…" : "生成令牌" }}</button>
        </div>
      </form>
    </template>
    <template v-else>
      <div class="secret-step">
        <div class="secret-step__success"><span><CheckCircle2 :size="26" /></span><h3>{{ created?.tokenRecord.name }} 已启用</h3><p>请立即保存。出于安全原因，关闭后将无法再次查看完整令牌。</p></div>
        <div class="token-reveal">
          <div class="token-reveal__top"><span><KeyRound :size="16" /> REST 令牌</span><span>{{ created?.tokenRecord.scopes.length }} SCOPES</span></div>
          <code>{{ created?.value }}</code>
          <button class="button button--soft button--compact" type="button" @click="copy"><Check v-if="copied" :size="15" /><Copy v-else :size="15" /> {{ copied ? "已复制" : "复制令牌" }}</button>
        </div>
        <div class="endpoint-card">
          <span>QUICK TEST</span>
          <code>curl -H "Authorization: Bearer {{ created?.value?.slice(0, 18) }}…" "{{ api.baseUrl() }}/api/v1/bootstrap"</code>
        </div>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="dialog-actions"><button class="button button--primary" type="button" @click="emit('close')">我已安全保存令牌</button></div>
      </div>
    </template>
  </ModalShell>
</template>
