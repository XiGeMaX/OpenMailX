<script setup lang="ts">
import { computed, ref } from "vue";
import {
  ArrowRight,
  CheckCircle2,
  KeyRound,
  LoaderCircle,
  LockKeyhole,
  LogIn,
  Mail,
  ShieldCheck,
  UserPlus,
  Users,
} from "lucide-vue-next";
import { errorMessage, loginAccount, registerAccount } from "../workspace";

const props = defineProps<{ setupRequired: boolean }>();
const mode = ref<"login" | "register">(props.setupRequired ? "register" : "login");
const name = ref("");
const email = ref("");
const password = ref("");
const confirmPassword = ref("");
const inviteCode = ref("");
const working = ref(false);
const formError = ref("");
const awaitingApproval = ref(false);
const isRegister = computed(() => props.setupRequired || mode.value === "register");

function chooseMode(next: "login" | "register"): void {
  mode.value = next;
  formError.value = "";
  awaitingApproval.value = false;
}

async function submit(): Promise<void> {
  formError.value = "";
  if (!email.value.trim() || !password.value) {
    formError.value = "请填写邮箱地址和密码。";
    return;
  }
  if (isRegister.value) {
    if (!name.value.trim()) {
      formError.value = "请填写显示名称。";
      return;
    }
    if (password.value.length < 10) {
      formError.value = "密码至少需要 10 个字符。";
      return;
    }
    if (password.value !== confirmPassword.value) {
      formError.value = "两次输入的密码不一致。";
      return;
    }
  }
  working.value = true;
  try {
    if (isRegister.value) {
      const result = await registerAccount({
        name: name.value.trim(),
        email: email.value.trim(),
        password: password.value,
        inviteCode: inviteCode.value.trim() || undefined,
      });
      if (result.requiresApproval) {
        awaitingApproval.value = true;
        password.value = "";
        confirmPassword.value = "";
      }
    } else {
      await loginAccount({ email: email.value.trim(), password: password.value });
    }
  } catch (error) {
    formError.value = errorMessage(error);
  } finally {
    working.value = false;
  }
}
</script>

<template>
  <main class="auth-screen">
    <div class="auth-screen__texture" aria-hidden="true"></div>
    <header class="auth-header">
      <a class="brand brand--large" href="#" aria-label="OpenMailX" @click.prevent>
        <img class="brand__mark" src="/icon.svg" alt="" aria-hidden="true" />
        <span>OpenMailX</span>
      </a>
      <span class="auth-header__badge"><LockKeyhole :size="14" /> 本机加密工作区</span>
    </header>

    <section class="auth-layout">
      <div class="auth-story">
        <p class="eyebrow eyebrow--bright"><ShieldCheck :size="14" /> PRIVATE BY DEFAULT</p>
        <h1 v-if="props.setupRequired">先建立你的<br /><em>管理员账户。</em></h1>
        <h1 v-else>回到只属于你的<br /><em>邮件工作区。</em></h1>
        <p class="auth-story__lead">
          <template v-if="props.setupRequired">
            这是本机工作区的首位用户，将自动成为管理员。之后注册的成员需要管理员批准，或持有管理员创建的邀请码。
          </template>
          <template v-else>
            每位成员都有独立的邮箱、日历、联系人、任务和自动化凭据。数据保存在同一个本机加密数据库中，由服务端严格隔离。
          </template>
        </p>
        <div class="auth-points">
          <article>
            <span><Users :size="18" /></span>
            <div><strong>独立工作区</strong><p>账户、设置、令牌与审批不会跨用户出现。</p></div>
          </article>
          <article>
            <span><UserPlus :size="18" /></span>
            <div><strong>受控加入</strong><p>开放注册进入待审批队列，邀请码可直接激活。</p></div>
          </article>
          <article>
            <span><KeyRound :size="18" /></span>
            <div><strong>只存密码哈希</strong><p>密码使用 bcrypt 处理，登录会话以不可逆哈希保存。</p></div>
          </article>
        </div>
        <div class="auth-local-note">
          <span class="auth-local-note__signal"></span>
          <div><strong>仅监听 127.0.0.1</strong><p>账户验证、邮件同步与数据访问都在这台设备完成。</p></div>
        </div>
      </div>

      <section class="auth-panel" aria-label="账户访问">
        <div v-if="awaitingApproval" class="auth-pending">
          <span class="auth-pending__icon"><CheckCircle2 :size="28" /></span>
          <p class="eyebrow">REGISTRATION RECEIVED</p>
          <h2>注册已提交</h2>
          <p>管理员批准后，使用刚才的邮箱和密码登录。邀请码需要在注册时填写。</p>
          <button class="button button--primary" type="button" @click="chooseMode('login')">
            返回登录
          </button>
        </div>

        <template v-else>
          <div class="auth-panel__heading">
            <p class="eyebrow">{{ props.setupRequired ? "FIRST ADMINISTRATOR" : isRegister ? "JOIN WORKSPACE" : "WELCOME BACK" }}</p>
            <h2>{{ props.setupRequired ? "创建管理员账户" : isRegister ? "注册新成员" : "登录 OpenMailX" }}</h2>
            <p v-if="props.setupRequired">首个注册用户自动获得管理员权限，并接管升级前已有的本机工作区数据。</p>
            <p v-else-if="isRegister">不填写邀请码时会进入管理员审批队列；有效邀请码会直接激活账户。</p>
            <p v-else>输入本机账户的邮箱和密码继续。</p>
          </div>

          <div v-if="!props.setupRequired" class="auth-tabs" role="tablist" aria-label="登录或注册">
            <button type="button" role="tab" :aria-selected="mode === 'login'" :class="{ active: mode === 'login' }" @click="chooseMode('login')">
              <LogIn :size="15" /> 登录
            </button>
            <button type="button" role="tab" :aria-selected="mode === 'register'" :class="{ active: mode === 'register' }" @click="chooseMode('register')">
              <UserPlus :size="15" /> 注册
            </button>
          </div>

          <form class="auth-form" @submit.prevent="submit">
            <label v-if="isRegister">
              <span>显示名称</span>
              <input v-model="name" autocomplete="name" maxlength="120" placeholder="你的名字" :disabled="working" />
            </label>
            <label>
              <span>邮箱地址</span>
              <div class="auth-input"><Mail :size="16" /><input v-model="email" type="email" autocomplete="email" placeholder="name@example.com" :disabled="working" /></div>
            </label>
            <label>
              <span>密码</span>
              <div class="auth-input"><LockKeyhole :size="16" /><input v-model="password" type="password" :autocomplete="isRegister ? 'new-password' : 'current-password'" placeholder="至少 10 个字符" :disabled="working" /></div>
            </label>
            <label v-if="isRegister">
              <span>确认密码</span>
              <div class="auth-input"><LockKeyhole :size="16" /><input v-model="confirmPassword" type="password" autocomplete="new-password" placeholder="再次输入密码" :disabled="working" /></div>
            </label>
            <label v-if="isRegister && !props.setupRequired">
              <span>邀请码 <small>可选</small></span>
              <div class="auth-input"><KeyRound :size="16" /><input v-model="inviteCode" autocomplete="off" autocapitalize="characters" placeholder="OMX-XXXX-XXXX" :disabled="working" /></div>
            </label>
            <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
            <button class="button button--primary auth-submit" type="submit" :disabled="working">
              <LoaderCircle v-if="working" :size="17" class="spinning" />
              <component :is="isRegister ? UserPlus : LogIn" v-else :size="17" />
              {{ working ? "请稍候…" : props.setupRequired ? "创建管理员并进入" : isRegister ? "提交注册" : "登录" }}
              <ArrowRight v-if="!working" :size="16" />
            </button>
          </form>
        </template>
      </section>
    </section>

    <footer class="auth-footer">
      <span>SQLCipher 加密</span><i></i><span>本机账户隔离</span><i></i><span>OpenMailX 0.2</span>
    </footer>
  </main>
</template>
