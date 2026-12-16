<script setup lang="ts">
import { computed, reactive, ref } from "vue";
import { Check, Cloud, HardDrive, Mail, Server } from "lucide-vue-next";
import ModalShell from "./ModalShell.vue";
import { api, ApiError } from "../api";
import { addToast, createLocalWorkspace, errorMessage, loadWorkspace, state } from "../workspace";
import type { Account } from "../types";

const emit = defineEmits<{ close: [] }>();
const providers = [
  { id: "local", label: "本地工作区", note: "完全离线，适合本地邮件与个人数据", icon: HardDrive },
  { id: "imap", label: "IMAP / SMTP", note: "通用邮箱账户", icon: Server },
  { id: "gmail", label: "Gmail", note: "Google 账户与 OAuth", icon: Mail },
  { id: "microsoft", label: "Microsoft", note: "Outlook 与 Microsoft 365", icon: Cloud },
];
const form = reactive({ provider: "local", name: "", email: "", accent: "#2563d9" });
const working = ref(false);
const fieldError = ref("");
const isLocal = computed(() => form.provider === "local");

async function submit(): Promise<void> {
  fieldError.value = "";
  if (!form.name.trim() || !form.email.trim()) {
    fieldError.value = "请填写账户名称和邮箱地址。";
    return;
  }
  working.value = true;
  try {
    if (isLocal.value) {
      const account = await createLocalWorkspace(form.name.trim(), form.email.trim());
      if (account) emit("close");
      return;
    }
    const account = await api.post<Account>("/api/v1/accounts", {
      provider: form.provider,
      name: form.name.trim(),
      email: form.email.trim(),
      status: "needs-setup",
      accent: form.accent,
      capabilities: ["mail", "calendar", "contacts", "tasks"],
    });
    state.accounts = [...state.accounts, account];
    await loadWorkspace();
    addToast("账户已加入工作区。外部服务连接器将在同步设置中完成授权。", "success");
    emit("close");
  } catch (error) {
    fieldError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}
</script>

<template>
  <ModalShell title="连接邮箱账户" eyebrow="LOCAL-FIRST MAIL" size="medium" @close="emit('close')">
    <form class="stack-form" @submit.prevent="submit">
      <div class="provider-grid" role="radiogroup" aria-label="邮箱类型">
        <button
          v-for="provider in providers"
          :key="provider.id"
          class="provider-option"
          :class="{ 'is-selected': form.provider === provider.id }"
          type="button"
          role="radio"
          :aria-checked="form.provider === provider.id"
          @click="form.provider = provider.id"
        >
          <span class="provider-option__icon"><component :is="provider.icon" :size="21" /></span>
          <span class="provider-option__copy">
            <strong>{{ provider.label }}</strong>
            <small>{{ provider.note }}</small>
          </span>
          <span v-if="form.provider === provider.id" class="provider-option__check"><Check :size="14" /></span>
        </button>
      </div>
      <div class="form-grid">
        <label class="field">
          <span>显示名称</span>
          <input v-model="form.name" autocomplete="name" placeholder="Aster Studio" autofocus />
        </label>
        <label class="field">
          <span>邮箱地址</span>
          <input v-model="form.email" type="email" autocomplete="email" placeholder="hello@example.com" />
        </label>
      </div>
      <div v-if="!isLocal" class="inline-notice">
        <Server :size="18" />
        <p>这里先创建本地账户边界。IMAP、SMTP、OAuth 和 DAV 的连接信息会在账户的同步面板中单独保存到系统密钥串。</p>
      </div>
      <label class="field field--accent">
        <span>识别色</span>
        <div class="accent-row">
          <button
            v-for="color in ['#2563d9', '#d35f39', '#2c8b68', '#9a55d6', '#cf8a1d']"
            :key="color"
            type="button"
            class="accent-swatch"
            :class="{ 'is-selected': form.accent === color }"
            :style="{ '--swatch': color }"
            :aria-label="`选择 ${color}`"
            @click="form.accent = color"
          ></button>
        </div>
      </label>
      <p v-if="fieldError" class="form-error" role="alert">{{ fieldError }}</p>
      <div class="dialog-actions">
        <button class="button button--ghost" type="button" @click="emit('close')">取消</button>
        <button class="button button--primary" type="submit" :disabled="working">
          {{ working ? "正在创建…" : isLocal ? "创建本地账户" : "添加账户" }}
        </button>
      </div>
    </form>
  </ModalShell>
</template>
