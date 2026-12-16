<script setup lang="ts">
import { ref } from "vue";
import { Check, Copy, KeyRound, LoaderCircle, RefreshCw, ShieldCheck } from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import { api } from "../api";
import { addToast, errorMessage } from "../workspace";
import type { Invitation } from "../types";

const emit = defineEmits<{ close: []; created: [invitation: Invitation] }>();
const code = ref("");
const label = ref("");
const maxUses = ref(1);
const expiresAt = ref("");
const working = ref(false);
const formError = ref("");
const created = ref<Invitation | null>(null);
const copied = ref(false);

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
    formError.value = "邀请码需为 4–48 位字母、数字、连字符或下划线。";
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
    addToast("邀请码已复制。", "success");
  } catch {
    addToast("无法访问剪贴板，请手动选择邀请码。", "danger");
  }
}
</script>

<template>
  <ModalShell title="创建邀请码" eyebrow="CUSTOM INVITATION" size="small" @close="emit('close')">
    <div v-if="created" class="invite-success">
      <span class="invite-success__icon"><ShieldCheck :size="25" /></span>
      <h3>邀请码已经生效</h3>
      <p>成员注册时填写它即可直接激活账户，无需等待审批。</p>
      <button class="invite-code-display" type="button" @click="copyCode">
        <code>{{ created.code }}</code>
        <span><Check v-if="copied" :size="15" />{{ copied ? "已复制" : "复制" }}<Copy v-if="!copied" :size="15" /></span>
      </button>
      <dl class="invite-success__meta">
        <div><dt>用途</dt><dd>{{ created.label || "未填写备注" }}</dd></div>
        <div><dt>次数</dt><dd>{{ created.maxUses === 0 ? "不限次数" : `${created.maxUses} 次` }}</dd></div>
        <div><dt>到期</dt><dd>{{ created.expiresAt ? new Date(created.expiresAt).toLocaleString("zh-CN") : "永不过期" }}</dd></div>
      </dl>
    </div>

    <form v-else class="invite-form" @submit.prevent="createInvitation">
      <div class="invite-form__intro">
        <span><KeyRound :size="18" /></span>
        <p>邀请码保存在加密数据库中。留空会自动生成随机码，也可以直接输入团队约定的自定义代码。</p>
      </div>
      <label>
        <span>自定义邀请码 <small>留空则自动生成</small></span>
        <div class="invite-code-input">
          <input v-model="code" autocomplete="off" autocapitalize="characters" maxlength="48" placeholder="例如 TEAM-2026" />
          <button class="button button--soft button--compact" type="button" @click="generateCode"><RefreshCw :size="14" /> 随机生成</button>
        </div>
      </label>
      <label>
        <span>用途备注</span>
        <input v-model="label" maxlength="120" placeholder="例如：设计团队、外部协作" />
      </label>
      <div class="invite-form__grid">
        <label>
          <span>可使用次数</span>
          <select v-model.number="maxUses">
            <option :value="1">1 次</option>
            <option :value="5">5 次</option>
            <option :value="10">10 次</option>
            <option :value="25">25 次</option>
            <option :value="100">100 次</option>
            <option :value="0">不限次数</option>
          </select>
        </label>
        <label>
          <span>到期时间 <small>可选</small></span>
          <input v-model="expiresAt" type="datetime-local" />
        </label>
      </div>
      <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
      <div class="invite-form__hint"><ShieldCheck :size="14" /> 普通成员无法查看、创建或撤销邀请码。</div>
    </form>

    <template #footer>
      <template v-if="created">
        <button class="button button--primary" type="button" @click="emit('close')">完成</button>
      </template>
      <template v-else>
        <button class="button button--quiet" type="button" :disabled="working" @click="emit('close')">取消</button>
        <button class="button button--primary" type="button" :disabled="working" @click="createInvitation">
          <LoaderCircle v-if="working" :size="16" class="spinning" />
          <KeyRound v-else :size="16" /> {{ working ? "正在创建…" : "创建邀请码" }}
        </button>
      </template>
    </template>
  </ModalShell>
</template>
