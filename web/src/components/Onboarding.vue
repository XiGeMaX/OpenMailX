<script setup lang="ts">
import { ref } from "vue";
import {
  ArrowRight,
  Check,
  Database,
  KeyRound,
  Mail,
  ShieldCheck,
  Sparkles,
  WifiOff,
} from "lucide-vue-next";
import { createLocalWorkspace, errorMessage, seedDemo, state } from "../workspace";

const emit = defineEmits<{ connect: [] }>();
const showLocal = ref(false);
const name = ref("");
const email = ref("");
const working = ref(false);
const formError = ref("");

async function createLocal(): Promise<void> {
  if (!name.value.trim() || !email.value.trim()) {
    formError.value = "请填写账户名称和邮箱地址。";
    return;
  }
  working.value = true;
  formError.value = "";
  try {
    await createLocalWorkspace(name.value.trim(), email.value.trim());
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}
</script>

<template>
  <main class="onboarding">
    <div class="onboarding__wash" aria-hidden="true"></div>
    <header class="onboarding__header">
      <a class="brand brand--large" href="#" aria-label="openmailx">
        <span class="brand__mark"><Mail :size="20" stroke-width="2.3" /></span>
        <span>openmailx</span>
      </a>
      <span class="onboarding__version">LOCAL PREVIEW · 0.1</span>
    </header>

    <section class="onboarding__hero">
      <div class="onboarding__copy">
        <p class="eyebrow eyebrow--bright"><Sparkles :size="14" /> LINUX · MAC · WINDOWS</p>
        <h1>你的邮件，<br /><em>终于只属于你。</em></h1>
        <p class="onboarding__lead">
          openmailx 把邮件、日历、联系人与任务放进一个加密的本地工作区。没有 wino 账户，没有云端中转。
        </p>
        <div class="onboarding__actions">
          <button class="button button--hero" type="button" :disabled="state.connecting" @click="seedDemo">
            <span>打开演示工作区</span>
            <ArrowRight :size="18" />
          </button>
          <button class="button button--hero-quiet" type="button" @click="emit('connect')">
            连接我的邮箱
          </button>
          <button class="text-action" type="button" @click="showLocal = !showLocal">
            <Database :size="15" /> 创建空白本地工作区
          </button>
        </div>
        <Transition name="form-reveal">
          <form v-if="showLocal" class="onboarding__local-form" @submit.prevent="createLocal">
            <label>
              <span>工作区名称</span>
              <input v-model="name" placeholder="Personal" autocomplete="name" />
            </label>
            <label>
              <span>邮箱地址</span>
              <input v-model="email" type="email" placeholder="me@example.com" autocomplete="email" />
            </label>
            <button class="button button--primary button--compact" type="submit" :disabled="working">
              {{ working ? "创建中…" : "创建" }}
            </button>
          </form>
        </Transition>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
      </div>

      <div class="onboarding__stage" aria-label="openmailx 特性预览">
        <div class="stage-window">
          <div class="stage-window__top">
            <span class="traffic traffic--red"></span>
            <span class="traffic traffic--amber"></span>
            <span class="traffic traffic--green"></span>
            <span class="stage-window__title">Unified Inbox</span>
          </div>
          <div class="stage-window__body">
            <aside class="stage-sidebar">
              <span class="stage-pill stage-pill--active"></span>
              <span class="stage-pill"></span>
              <span class="stage-pill stage-pill--short"></span>
              <span class="stage-pill stage-pill--lower"></span>
              <span class="stage-pill stage-pill--lower-short"></span>
            </aside>
            <div class="stage-list">
              <article class="stage-mail stage-mail--featured">
                <span class="stage-avatar stage-avatar--blue">M</span>
                <div><b>The quiet launch issue</b><p>Maya folded the final notes into the draft…</p></div>
                <small>12m</small>
              </article>
              <article class="stage-mail">
                <span class="stage-avatar stage-avatar--amber">J</span>
                <div><b>Friday planning</b><p>Three small accessibility fixes before we ship.</p></div>
                <small>54m</small>
              </article>
              <article class="stage-mail">
                <span class="stage-avatar stage-avatar--green">S</span>
                <div><b>A note from the garden</b><p>Planting day begins at nine on Saturday.</p></div>
                <small>21h</small>
              </article>
              <div class="stage-reading">
                <p class="stage-reading__meta">MAYA CHEN · 12 MINUTES AGO</p>
                <h3>The quiet launch issue is ready for review</h3>
                <p>I folded the last round of feedback into the final draft. The pacing feels much clearer now.</p>
                <span class="stage-reading__rule"></span>
                <p>Could you read the launch piece once before noon?</p>
              </div>
            </div>
          </div>
        </div>
        <span class="stage-chip stage-chip--encrypted"><ShieldCheck :size="15" /> SQLCipher 加密</span>
        <span class="stage-chip stage-chip--offline"><WifiOff :size="15" /> 无账户也能工作</span>
        <span class="stage-chip stage-chip--keys"><KeyRound :size="15" /> 系统钥匙串</span>
      </div>
    </section>

    <footer class="onboarding__footer">
      <div class="privacy-row">
        <span><Check :size="14" /> 本机回环服务</span>
        <span><Check :size="14" /> 三档 MCP 权限</span>
        <span><Check :size="14" /> Apache 2.0 开源</span>
      </div>
      <p>Designed for calm, fast work.</p>
    </footer>
  </main>
</template>
