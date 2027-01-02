import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const read = (name: string) => readFileSync(new URL(`./src/${name}`, import.meta.url), "utf8");
const index = readFileSync(new URL("./index.html", import.meta.url), "utf8");
const css = {
  base: read("styles.css"),
  unified: read("styles-unified.css"),
  controls: read("styles-controls.css"),
  settings: read("styles-settings.css"),
  modules: read("styles-modules.css"),
  auth: read("styles-auth.css"),
};
const all = Object.values(css).join("\n");

test("移动端锁定页面缩放并屏蔽放大手势", () => {
  assert.match(index, /width=device-width/);
  assert.match(index, /minimum-scale=1\.0/);
  assert.match(index, /maximum-scale=1\.0/);
  assert.match(index, /user-scalable=no/);
  assert.match(index, /viewport-fit=cover/);
  assert.match(index, /interactive-widget=resizes-content/);
  assert.match(css.base, /html\s*\{[^}]*touch-action:\s*pan-x pan-y/);
  assert.match(css.base, /body\s*\{[^}]*touch-action:\s*pan-x pan-y/);
  const viewport = read("viewport.ts");
  assert.match(viewport, /"gesturestart", "gesturechange", "gestureend"/);
  assert.match(viewport, /event\.touches\.length > 1/);
  assert.match(viewport, /passive:\s*false/);
});

test("独立页面、模块页和通知均使用安全区", () => {
  assert.match(css.base, /--safe-area-top:\s*env\(safe-area-inset-top/);
  assert.match(css.base, /--safe-area-bottom:\s*env\(safe-area-inset-bottom/);
  assert.match(css.auth, /max\(var\(--auth-page-pad-top\), var\(--safe-area-top/);
  assert.match(css.auth, /max\(var\(--auth-page-pad-bottom\), var\(--safe-area-bottom/);
  assert.match(css.unified, /calc\(var\(--ui-space-8\) \+ var\(--safe-area-bottom/);
  assert.match(css.base, /\.toast-viewport\s*\{[^}]*var\(--safe-area-bottom/);
  assert.match(css.base, /\.thread-list\s*\{[^}]*calc\(20px \+ var\(--safe-area-bottom/);
  assert.match(css.base, /\.reply-dock\s*\{[^}]*bottom:\s*calc\(18px \+ var\(--safe-area-bottom/);
  assert.match(read("styles-onboarding.css"), /\.onboarding\s*\{[^}]*var\(--safe-area-top/);
  assert.match(read("styles-pin.css"), /\.pin-screen\s*\{[^}]*var\(--safe-area-top/);
});

test("移动端收件箱仅在列表顶部下拉同步并锁定纵向手势", () => {
  const mailView = read("components/MailView.vue");
  assert.match(mailView, /ref="threadList"/);
  assert.match(mailView, /addEventListener\("touchmove", handlePullTouchMove, \{ passive: false \}\)/);
  assert.match(mailView, /resolveTouchGestureAxis\(deltaX, deltaY\)/);
  assert.match(mailView, /shouldCommitGesture\(\{[\s\S]*?distanceThreshold: PULL_SYNC_THRESHOLD/);
  assert.match(mailView, /const pullDistance = useMotionValue\(0\)/);
  assert.match(mailView, /syncAccount\(accountId, false\)/);
  assert.match(mailView, /threadList\.value\?\.scrollTop \?\? 1\) <= 0/);
});

test("邮件滑动只展开操作按钮，点击后才执行归档或标记", () => {
  const row = read("components/SwipeThreadRow.vue");
  const finishPointer = row.slice(
    row.indexOf("function finishPointer"),
    row.indexOf("function emitSwipeAction"),
  );
  assert.doesNotMatch(finishPointer, /emitSwipeAction/);
  assert.match(row, /@click\.stop="executeAction\('end'\)"/);
  assert.match(row, /@click\.stop="executeAction\('start'\)"/);
  assert.match(row, /'is-revealed': revealedAction === 'end'/);
  assert.match(row, /SWIPE_OPEN_THRESHOLD = 44/);
  assert.match(row, /const offset = useMotionValue\(0\)/);
  assert.match(row, /velocityTracker\.velocityAt\(now\)/);
  assert.doesNotMatch(row, /offset\.value\s*=/);
  assert.match(css.base, /\.thread-swipe-action\.is-revealed\s*\{[^}]*pointer-events:\s*auto/);
});

test("移动端抽屉、阅读器与弹层使用同一套可中断手势模型", () => {
  const compose = read("components/ComposeSheet.vue");
  const sidebar = read("components/AppSidebar.vue");
  const modal = read("components/ModalShell.vue");
  const mailView = read("components/MailView.vue");
  for (const source of [compose, sidebar, modal, mailView]) {
    assert.match(source, /GestureVelocityTracker/);
    assert.match(source, /shouldCommitGesture\(/);
    assert.match(source, /constrainWithRubberBand\(/);
  }
  assert.match(compose, /const panelX = useTransform\(panelOffset/);
  assert.match(sidebar, /const sidebarScrimOpacity = useTransform\(sidebarX/);
  assert.match(sidebar, /return -\(width \+ 16\) \* directionMultiplier\.value/);
  assert.match(sidebar, /@click\.capture="blockSwipeClick"/);
  assert.match(modal, /const scrimOpacity = useTransform\(\(\) =>/);
  assert.match(mailView, /function finishReaderGesture/);
  assert.match(mailView, /@pointercancel="finishReaderGesture\(\$event, true\)"/);
  assert.match(mailView, /@click\.capture="blockReaderSwipeClick"/);
  assert.match(css.base, /\.modal-header\s*\{[^}]*touch-action:\s*none/);
  assert.match(css.base, /@media \(max-width: 760px\)[\s\S]*?\.reader-pane\s*\{[^}]*touch-action:\s*pan-y/);
  assert.match(css.base, /\.sidebar-mobile-scrim[\s\S]*?opacity:/);
});

test("PIN 锁定页使用全屏 ASCII 流场与镜像进出场动画", () => {
  const pinCss = read("styles-pin.css");
  const pinView = read("components/PinLockView.vue");
  const pinField = read("usePinAsciiField.ts");
  const app = read("App.vue");
  assert.match(pinView, /class="pin-screen"[\s\S]*?<canvas[^>]*class="pin-field"/);
  assert.match(app, /@verify-start="holdPinOverlay"/);
  assert.match(app, /@unlock-transition="releasePinOverlay"/);
  assert.match(pinField, /const GLYPHS = "[.,:;+*x#%@]+"/);
  assert.match(pinField, /requestAnimationFrame\(animate\)/);
  assert.match(pinField, /createGlyphAtlas/);
  assert.match(pinField, /COMPACT_FRAME_INTERVAL = 1000 \/ 30/);
  assert.doesNotMatch(pinView, /pin-account|pin-header__status|pin-field__veil|pin-panel__beam/);
  assert.match(pinCss, /\.pin-field\s*\{[^}]*position:\s*absolute/);
  assert.match(pinCss, /\.pin-screen\.screen-fade-enter-active \.pin-panel/);
  assert.match(pinCss, /\.pin-screen\.screen-fade-leave-active \.pin-panel/);
  assert.match(pinCss, /@keyframes pin-panel-enter[\s\S]*?translate3d\(24px, 0, 0\)/);
  assert.match(pinCss, /@keyframes pin-panel-exit[\s\S]*?translate3d\(24px, 0, 0\)/);
  assert.match(pinCss, /@media \(prefers-reduced-motion: reduce\)[\s\S]*?\.pin-screen\.screen-fade-enter-active/);
});

test("控件令牌覆盖图标按钮与动作组间距", () => {
  assert.match(css.unified, /--ui-control-icon:\s*36px/);
  assert.match(css.unified, /--ui-action-gap:\s*var\(--ui-space-2\)/);
  assert.match(css.unified, /\.icon-button\s*\{[^}]*width:\s*var\(--ui-control-icon\)/);
  assert.match(css.base, /\.reader-more-control\s*\{[^}]*var\(--ui-control-icon\)/);
});

test("带文字图标按钮允许换行且保持内容居中", () => {
  const rule = css.unified.match(/\.icon-button--labeled\s*\{([^}]*)\}/);
  assert.ok(rule, "missing .icon-button--labeled rule in styles-unified.css");
  assert.match(rule![1], /height:\s*auto/);
  assert.match(rule![1], /min-height:\s*var\(--ui-control-icon\)/);
  assert.match(rule![1], /align-items:\s*center/);
  assert.match(rule![1], /justify-content:\s*center/);
});

test("行内动作组统一 8px 间距并允许换行", () => {
  const start = css.unified.indexOf("\n.member-row__actions,\n.invitation-row__actions,");
  assert.ok(start >= 0, "missing action-group list in styles-unified.css");
  const block = css.unified.slice(start, css.unified.indexOf("}", start));
  for (const selector of [
    ".invitation-row__actions",
    ".notification-channel__actions",
    ".account-sync-row__actions",
    ".grant-dialog__actions > div:last-child",
    ".backup-card footer",
    ".account-settings__actions",
    ".contact-hero__actions",
    ".background-editor__actions",
    ".microsoft-oauth__actions",
    ".compose-footer__left",
  ]) {
    assert.ok(block.includes(selector), `action-group list must include ${selector}`);
  }
  assert.match(block, /gap:\s*var\(--ui-action-gap\)/);
  assert.match(block, /flex-wrap:\s*wrap/);
  assert.match(block, /align-items:\s*center/);
  // 后置的移动端媒体块不得再把动作组间距压回 4/6px
  assert.doesNotMatch(css.unified, /\.(account-sync-row|notification-channel|notification-form|ai-assistant-config)__actions\s*\{\s*gap:\s*\d+px/);
});

test("认证主按钮统一使用大号控件高度", () => {
  assert.match(css.unified, /\.button\.auth-submit,\s*\.gateway-login-actions \.button\s*\{[^}]*min-height:\s*var\(--ui-control-lg\)/);
  assert.match(css.auth, /\.auth-submit\s*\{[^}]*min-height:\s*var\(--ui-control-lg\)/);
  assert.match(css.auth, /\.gateway-login-actions \.button\s*\{[^}]*min-height:\s*var\(--ui-control-lg\)/);
});

test("加载态不能用 :last-child 猜测尾部箭头", () => {
  assert.doesNotMatch(all, /svg:last-child\s*\{[^}]*margin-inline-start:\s*auto/);
  assert.match(css.auth, /\.auth-submit__arrow\s*\{[^}]*margin-inline-start:\s*auto/);
});

test("网关主按钮文字与下方按钮居中对齐", () => {
  assert.match(css.auth, /\.gateway-login-primary\s*\{[^}]*position:\s*relative/);
  const arrow = css.auth.match(/\.gateway-login-primary__arrow\s*\{([^}]*)\}/);
  assert.ok(arrow, "missing gateway primary arrow rule");
  assert.match(arrow![1], /position:\s*absolute/);
  assert.match(arrow![1], /inset-inline-end:\s*16px/);
  assert.doesNotMatch(arrow![1], /margin-inline-start:\s*auto/);
});

test("界面缩放刻度按真实百分比定位", () => {
  const settingsView = read("components/SettingsView.vue");
  const bounds = css.settings.match(/\.interface-scale-bounds\s*\{([^}]*)\}/);
  assert.match(settingsView, /interfaceScaleStops = \[INTERFACE_SCALE_MIN, INTERFACE_SCALE_DEFAULT, INTERFACE_SCALE_MAX\]/);
  assert.match(settingsView, /'--scale-stop': `\$\{stop\.progress\}%`/);
  assert.ok(bounds);
  assert.match(bounds![1], /position:\s*relative/);
  assert.match(css.settings, /\.interface-scale-bounds > span\s*\{[^}]*inset-inline-start:\s*var\(--scale-stop\)/);
});

test("Web 设备码登录先展示验证码并等待用户点击跳转", () => {
  const dialog = read("components/AccountDialog.vue");
  const start = dialog.indexOf("async function startMicrosoftOAuth");
  const end = dialog.indexOf("async function completeMicrosoftOAuthCode");
  const flow = dialog.slice(start, end);
  assert.match(flow, /const reservedWindow = isDesktopRuntime\(\) \? reserveExternalURLWindow\(\) : null/);
  assert.match(flow, /void autoCopyMicrosoftOAuthCode\(result\.deviceCode\.userCode\)/);
  assert.match(flow, /if \(isDesktopRuntime\(\)\) \{\s*windowUsed = await openExternalURL/);
});

test("翻译与 AI 入口统一命名为辅助功能", () => {
  const zh = read("locales/zh-CN.json");
  assert.match(zh, /"settings\.accessibility\.title": "辅助功能"/);
  assert.match(zh, /"settings\.nav\.accessibility": "辅助功能"/);
  assert.doesNotMatch(zh, /设置 → 翻译与 AI/);
});

test("邮箱导航保持简洁且账户同步按钮位于卡片头部右侧", () => {
  const sidebar = read("components/AppSidebar.vue");
  const settingsView = read("components/SettingsView.vue");
  assert.doesNotMatch(sidebar, /sidebar\.collapseMail/);
  const headerStart = settingsView.indexOf('class="account-sync-row__header"');
  const panelStart = settingsView.indexOf('class="account-sync-row__panel"', headerStart);
  assert.ok(headerStart >= 0 && panelStart > headerStart);
  assert.match(settingsView.slice(headerStart, panelStart), /@click="requestSync\(account\)"/);
  const headerRule = css.unified.match(/\.account-sync-row__header\s*\{([^}]*)\}/);
  assert.ok(headerRule);
  assert.match(headerRule![1], /flex-wrap:\s*nowrap/);
  const actionRule = css.unified.match(/\.account-sync-row__header > \.account-sync-row__actions\s*\{([^}]*)\}/);
  assert.ok(actionRule);
  assert.match(actionRule![1], /flex-wrap:\s*nowrap/);
});

test("AI 过滤邮件开关控制垃圾邮件关键词生成入口", () => {
  const settingsView = read("components/SettingsView.vue");
  const mailFilter = read("components/MailFilterSettings.vue");
  assert.match(settingsView, /aiDraft\.features\.spamFilter/);
  assert.match(mailFilter, /aiAssistantFeatureEnabled\("spamFilter"\)/);
  assert.match(mailFilter, /generateAISpamKeywords/);
});

test("AI 附件过滤开关控制附件筛选条件生成入口", () => {
  const settingsView = read("components/SettingsView.vue");
  const attachmentPanel = read("components/AttachmentCollectionPanel.vue");
  assert.match(settingsView, /aiDraft\.features\.attachmentFilter/);
  assert.match(attachmentPanel, /aiAssistantFeatureEnabled\("attachmentFilter"\)/);
  assert.match(attachmentPanel, /generateAIAttachmentFilter/);
});

test("Logo 锁手势偏好保存到用户设置并跨设备恢复", () => {
  const preferences = read("lockPreferences.ts");
  const workspace = read("workspace.ts");
  const settingsView = read("components/SettingsView.vue");
  assert.match(preferences, /LOGO_LOCK_SETTING_KEY = "security\.logo_lock_gesture"/);
  assert.match(workspace, /applyStoredLogoLock\(settings\)/);
  assert.match(workspace, /applyStoredLogoLock\(settings\.items\)/);
  assert.match(workspace, /persistLogoLockEnabled/);
  assert.match(settingsView, /persistLogoLockEnabled/);
});

test("阅读窗格用容器查询响应自身宽度", () => {
  assert.match(css.unified, /\.reader-pane\s*\{[^}]*container-type:\s*inline-size/);
  assert.match(css.unified, /@container reader-pane \(max-width: 600px\)/);
  const block = css.unified.slice(css.unified.indexOf("@container reader-pane"));
  assert.match(block, /\.reader-toolbar \.icon-button--labeled\s*\{[^}]*min-height:\s*var\(--ui-control-sm\)/);
});

test("对话框操作区统一右对齐与 8px 间距", () => {
  assert.match(css.base, /\.dialog-actions\s*\{[^}]*justify-content:\s*flex-end/);
  assert.match(css.base, /\.dialog-actions\s*\{[^}]*gap:\s*8px/);
  assert.match(css.unified, /\.dialog-actions\s*\{[^}]*gap:\s*var\(--ui-space-2\)/);
});

test("模块页头操作组按剩余宽度换行而不是竖排", () => {
  assert.doesNotMatch(css.modules, /\.module-header__actions\s*\{[^}]*flex-direction:\s*column-reverse/);
  assert.match(css.unified, /\.module-header__actions\s*\{[^}]*flex-wrap:\s*wrap/);
});

test("移动端选择器与颜色触发器保持 44px 触达高度", () => {
  const start = css.controls.indexOf("@media (max-width: 520px)");
  assert.ok(start >= 0);
  const block = css.controls.slice(start, css.controls.indexOf("\n}\n", start));
  assert.match(block, /\.ui-select__trigger,\s*\.ui-picker__trigger\s*\{[^}]*min-height:\s*var\(--ui-control-lg\)/);
  for (const selector of [".preset-select .ui-select__trigger", ".ui-color-picker__trigger", ".account-accent-picker .ui-color-picker__trigger"]) {
    assert.ok(block.includes(selector), `mobile touch-target rule must include ${selector}`);
  }
});

test("弹窗 #footer 插槽与 .dialog-actions 使用同一横排基线", () => {
  const rule = css.unified.match(/\.modal-footer\s*\{([^}]*)\}/);
  assert.ok(rule, "missing .modal-footer layout rule in styles-unified.css");
  assert.match(rule![1], /display:\s*flex/);
  assert.match(rule![1], /align-items:\s*center/);
  assert.match(rule![1], /justify-content:\s*flex-end/);
  assert.match(rule![1], /flex-wrap:\s*wrap/);
  assert.match(rule![1], /gap:\s*var\(--ui-space-2\)/);
});

test("阅读回复 dock 与同排图标按钮同高同圆角", () => {
  const rule = css.base.match(/\.reply-button\s*\{([^}]*)\}/);
  assert.ok(rule, "missing .reply-button rule in styles.css");
  assert.match(rule![1], /height:\s*var\(--ui-control-icon\)/);
  assert.match(rule![1], /border-radius:\s*var\(--ui-radius-control\)/);
});

test("恢复码表单的输入框与提交按钮同高（40px 令牌）", () => {
  assert.match(css.settings, /\.recovery-code-form input\s*\{[^}]*min-height:\s*var\(--ui-control-md\)/);
});

test("日历时间段导航簇同高同圆角", () => {
  const rule = css.modules.match(/\.calendar-toolbar__nav \.button--compact\s*\{([^}]*)\}/);
  assert.ok(rule, "missing .calendar-toolbar__nav .button--compact rule in styles-modules.css");
  assert.match(rule![1], /min-height:\s*var\(--ui-control-icon\)/);
  assert.match(rule![1], /border-radius:\s*var\(--ui-radius-control\)/);
});

test("被 overflow 裁剪的列表行改用内描边焦点环", () => {
  assert.match(
    css.base,
    /\.thread-row:focus-visible,\s*\.thread-row-wrap\.is-selected \.thread-row:focus-visible\s*\{[^}]*box-shadow:\s*inset 0 0 0 2px var\(--blue\)/,
  );
  // 选中行的 .motion-tab-slider 子元素盖在行自身的 inset 焦点环上，焦点环需画在滑块上
  assert.match(
    css.base,
    /\.thread-row:focus-visible > \.motion-tab-slider\s*\{[^}]*outline:\s*2px solid var\(--blue\)[^}]*outline-offset:\s*-2px/,
  );
});

test("紧凑排序选择器补回键盘焦点环", () => {
  assert.match(
    css.base,
    /\.list-context-row \.mail-sort-select \.ui-select__trigger:focus-visible\s*\{[^}]*box-shadow:\s*var\(--focus-ring\)/,
  );
});

test("立即同步按钮在后台同步期间显示旋转图标和状态文案", () => {
  const settingsView = read("components/SettingsView.vue");
  assert.match(settingsView, /function accountIsSyncing\(account: Account\): boolean/);
  assert.match(settingsView, /connection\?\.syncState === "syncing"/);
  assert.match(settingsView, /:aria-busy="accountIsSyncing\(account\)"/);
  assert.match(
    settingsView,
    /<LoaderCircle v-if="accountIsSyncing\(account\)"[^>]*class="spinning"/,
  );
  assert.match(
    settingsView,
    /accountIsSyncing\(account\) \? t\("settings\.sync\.syncing"\) : t\("settings\.accounts\.syncNow"\)/,
  );
});

test("全局背景提供多种主题色同步的动态 ASCII 预设并限制渲染开销", () => {
  const settingsView = read("components/SettingsView.vue");
  const asciiRenderer = read("asciiBackground.ts");
  const asciiComponent = read("components/AsciiBackground.vue");
  const zh = read("locales/zh-CN.json");
  assert.match(settingsView, /v-for="preset in ASCII_BACKGROUND_PRESETS"/);
  assert.match(settingsView, /@click="chooseAsciiBackground\(preset\.id\)"/);
  for (const preset of [
    "rain",
    "wave",
    "orbit",
    "terrain",
    "aurora",
    "vortex",
    "pulse",
    "starfield",
  ]) {
    assert.match(asciiRenderer, new RegExp(`id: "${preset}"`));
  }
  assert.match(asciiRenderer, /MAX_GRID_CELLS = 4200/);
  assert.match(asciiComponent, /parseCssColor/);
  assert.match(asciiComponent, /prefers-reduced-motion: reduce/);
  assert.match(asciiComponent, /document\.addEventListener\("visibilitychange"/);
  assert.match(asciiComponent, /new ResizeObserver/);
  assert.match(css.settings, /\.background-ascii-presets\s*\{[^}]*grid-template-columns/);
  assert.match(zh, /"settings\.appearance\.background\.modeAscii": "动态 ASCII"/);
});

test("ASCII 背景在手动同步时重组为数据传输并在完成后还原", () => {
  const appearance = read("appearance.ts");
  const appearanceSync = read("appearanceSync.ts");
  const settingsView = read("components/SettingsView.vue");
  const asciiRenderer = read("asciiBackground.ts");
  const asciiComponent = read("components/AsciiBackground.vue");
  const zh = read("locales/zh-CN.json");
  const en = read("locales/en-US.json");

  assert.match(appearance, /asciiSyncAnimation: "openmailx-ascii-sync-animation"/);
  assert.match(appearance, /export const asciiSyncAnimation = ref\(/);
  assert.match(appearance, /profile\.asciiSyncAnimation/);
  assert.match(appearance, /asciiSyncAnimation: profileBoolean\(profile\.asciiSyncAnimation, true\)/);
  assert.match(appearance, /asciiSyncAnimation\.value = true/);
  assert.match(appearanceSync, /asciiSyncAnimation/);

  assert.match(settingsView, /handleAsciiSyncAnimationToggle/);
  assert.match(
    settingsView,
    /:checked="backgroundMode === 'ascii' && asciiSyncAnimation"/,
  );
  assert.match(settingsView, /:disabled="backgroundMode !== 'ascii'"/);
  assert.match(settingsView, /settings\.appearance\.asciiSyncTitle/);

  assert.match(asciiRenderer, /SYNC_TRANSFER_GLYPHS/);
  assert.match(asciiRenderer, /drawSyncTransfer/);
  assert.match(asciiRenderer, /\[ OK \]/);
  assert.match(asciiRenderer, /\[ ERR \]/);
  assert.match(asciiRenderer, /syncBlend/);

  assert.match(asciiComponent, /state\.mailSyncPhase/);
  assert.match(asciiComponent, /SYNC_FRAME_DELAY = 28/);
  assert.match(asciiComponent, /SYNC_ENTER_DURATION = 520/);
  assert.match(asciiComponent, /SYNC_RESTORE_DURATION = 900/);
  assert.match(asciiComponent, /syncBlend = Math\.max\(0, syncBlend - delta \/ SYNC_RESTORE_DURATION\)/);
  assert.match(asciiComponent, /syncResult === "success"/);
  assert.match(asciiComponent, /!staticMotion\.value/);
  assert.match(zh, /"settings\.appearance\.asciiSyncTitle": "ASCII 同步动画"/);
  assert.match(en, /"settings\.appearance\.asciiSyncTitle": "ASCII sync animation"/);
});

test("README 不展示作者与发布者署名", () => {
  const readme = readFileSync(new URL("../README.md", import.meta.url), "utf8");
  assert.doesNotMatch(readme, /作者与发布者/);
  assert.doesNotMatch(readme, /XiGeMaX\/OpenMailX/);
});

test("PIN 页面移除冗余说明并收紧半透明面板", () => {
  const pinView = read("components/PinLockView.vue");
  const pinCss = read("styles-pin.css");
  assert.doesNotMatch(pinView, /pin-story__description/);
  assert.doesNotMatch(pinView, /pin\.noAccountPassword/);
  assert.doesNotMatch(pinView, /pin\.footerPrivate/);
  assert.match(pinCss, /--pin-panel-alpha:\s*max\(26%, var\(--material-opacity, 64%\)\)/);
  assert.match(pinCss, /\.pin-panel\s*\{[^}]*padding:\s*18px 20px 13px/);
  assert.match(pinCss, /\.pin-panel\s*\{[^}]*backdrop-filter:\s*blur\(26px\)/);
  // 面板头部（锁形印章与 PIN / 本地 图例）与表单标签重复，已简化移除。
  assert.doesNotMatch(pinView, /pin-panel__head|pin-panel__legend|pin-seal/);
  assert.doesNotMatch(pinCss, /\.pin-panel__head|\.pin-panel__legend|\.pin-seal/);
});

test("登录页复用 PIN 动态 ASCII 背景并保持极简文案", () => {
  const authView = read("components/AuthView.vue");
  const gatewayView = read("components/GatewayLoginView.vue");
  assert.match(authView, /usePinAsciiField\(authCanvas, authScreen, authFieldPhase\)/);
  assert.match(authView, /class="auth-screen auth-screen--ascii"/);
  assert.match(authView, /class="pin-field auth-field"/);
  assert.doesNotMatch(authView, /auth-header__badge|auth-story__lead|auth-points/);
  assert.doesNotMatch(authView, /auth-footer/);
  assert.match(gatewayView, /usePinAsciiField\(gatewayCanvas, gatewayScreen, gatewayFieldPhase\)/);
  assert.doesNotMatch(gatewayView, /auth-header__badge|gateway-login-panel__description/);
  assert.match(css.auth, /\.auth-screen\.screen-fade-enter-active \.auth-field/);
  assert.match(css.auth, /\.auth-panel\s*\{[^}]*var\(--auth-panel-alpha\)/);
});

test("首次登录后可直接跳过邮箱引导并持久记录", () => {
  const onboarding = read("components/Onboarding.vue");
  const app = read("App.vue");
  const workspace = read("workspace.ts");
  assert.match(onboarding, /defineEmits<\{ connect: \[\]; skip: \[\] \}>/);
  assert.match(onboarding, /@click="emit\('skip'\)"/);
  assert.match(onboarding, /t\("onboarding\.skip"\)/);
  assert.match(app, /state\.bootstrap\.isEmpty && !state\.onboardingDismissed/);
  assert.match(app, /@skip="dismissOnboarding"/);
  assert.match(workspace, /openmailx-onboarding-skipped:/);
  assert.match(workspace, /localStorage\.setItem\(`\$\{onboardingStoragePrefix\}\$\{state\.currentUser\.id\}`/);
});

test("ASCII 背景支持全局虚化和更低的材质透明度", () => {
  const settingsView = read("components/SettingsView.vue");
  const appearance = read("appearance.ts");
  const asciiCss = css.base.slice(css.base.indexOf(".ascii-background"));
  assert.match(asciiCss, /filter:\s*blur\(var\(--app-background-blur/);
  assert.doesNotMatch(
    settingsView,
    /:disabled="!backgroundActive \|\| backgroundBusy \|\| backgroundMode === 'ascii'"/,
  );
  assert.match(appearance, /MATERIAL_OPACITY_MIN = 5/);
  assert.match(appearance, /MATERIAL_OPACITY_DEFAULT = 64/);
  assert.match(css.base, /--material-surface:\s*color-mix\(in srgb, var\(--surface\) var\(--material-opacity/);
  assert.match(css.base, /--material-paper:\s*color-mix\(in srgb, var\(--paper\) var\(--material-opacity/);
});

test("统一材质令牌驱动主要表面并移除重复的硬编码表面", () => {
  assert.match(css.base, /--surface-raised:\s*var\(--material-surface-solid\)/);
  assert.match(css.base, /--material-surface-solid:\s*color-mix\(in srgb, var\(--surface-solid\) var\(--material-opacity/);
  assert.match(css.settings, /\.settings-nav\s*\{[^}]*background:\s*var\(--material-surface\)/);
  assert.match(css.settings, /\.settings-content\s*\{[^}]*background:\s*var\(--material-surface\)/);
  assert.match(css.settings, /\.settings-view\s*\{[^}]*background:\s*transparent/);
  assert.match(css.base, /\.thread-pane\s*\{[^}]*background:\s*var\(--material-surface\)/);
  assert.match(css.base, /\.thread-row\s*\{[^}]*background:\s*var\(--surface-raised\)/);
  assert.match(css.modules, /\.module-view\s*\{[^}]*background:\s*var\(--material-surface\)/);
  // 旧的逐区域覆盖已合并进令牌，不应再出现只对自定义背景生效的硬编码规则。
  assert.doesNotMatch(css.base, /:root\[data-background="custom"\] \.settings-content/);
  const baseSidebar = css.base.slice(css.base.indexOf(".sidebar {"), css.base.indexOf(".sidebar::after"));
  assert.doesNotMatch(baseSidebar, /backdrop-filter/);
  assert.doesNotMatch(css.settings, /\.settings-header\s*\{[^}]*backdrop-filter/);
});

test("全局范围滑块使用稳定的进度更新和 WebKit 外观", () => {
  const controls = css.controls;
  const settingsView = read("components/SettingsView.vue");
  assert.match(settingsView, /const rangeProgress = \(value: number, minimum: number, maximum: number\)/);
  assert.match(controls, /(?:^|\n)input\[type="range"\]\s*\{[^}]*-webkit-appearance:\s*none/);
  assert.match(controls, /input\[type="range"\]::-webkit-slider-runnable-track\s*\{[^}]*background-image:\s*linear-gradient/);
  assert.match(controls, /input\[type="range"\]::-webkit-slider-thumb\s*\{[^}]*-webkit-appearance:\s*none/);
});

test("活跃登录会话会滑动续期且非 401 错误不会清除会话", () => {
  const service = readFileSync(new URL("../internal/service/users.go", import.meta.url), "utf8");
  const serviceTest = readFileSync(new URL("../internal/service/users_test.go", import.meta.url), "utf8");
  const workspace = read("workspace.ts");
  assert.match(service, /userSessionRenewWindow = 24 \* time\.Hour/);
  assert.match(service, /expiresAt\.Sub\(now\) <= userSessionRenewWindow/);
  assert.match(serviceTest, /TestActiveUserSessionRenewsBeforeExpiry/);
  assert.match(
    workspace,
    /error instanceof ApiError && error\.status === 401[\s\S]*?clearUserSession\(\)/,
  );
});

test("阅读页不再显示邮件所属账户标签", () => {
  const mailView = read("components/MailView.vue");
  assert.doesNotMatch(mailView, /reader-account-pill/);
  assert.doesNotMatch(css.base, /\.reader-account-pill/);
});

test("外观设置支持 PC 与移动端分别同步并可恢复默认", () => {
  const appearance = read("appearance.ts");
  const sync = read("appearanceSync.ts");
  const workspace = read("workspace.ts");
  const settingsView = read("components/SettingsView.vue");
  const main = read("main.ts");
  const zh = read("locales/zh-CN.json");
  const en = read("locales/en-US.json");
  const service = readFileSync(new URL("../internal/service/settings.go", import.meta.url), "utf8");
  assert.match(appearance, /export interface AppearanceProfile/);
  assert.match(appearance, /export function currentAppearanceProfile/);
  assert.match(appearance, /export function applyAppearanceProfile/);
  assert.match(appearance, /export function resetAppearanceToDefaults/);
  assert.match(appearance, /Math\.round\(scale \/ INTERFACE_SCALE_STEP\)/);
  assert.match(sync, /appearance\.sync/);
  assert.match(sync, /appearance\.desktop/);
  assert.match(sync, /appearance\.mobile/);
  assert.match(sync, /function detectAppearanceProfileClass/);
  assert.match(sync, /Android\|iPhone\|iPad/);
  assert.match(sync, /JSON\.stringify\(profile\)/);
  assert.match(workspace, /applySyncedAppearanceSettings\(settings\)/);
  assert.match(workspace, /applySyncedAppearanceSettings\(settings\.items\)/);
  assert.match(main, /initializeAppearanceSync\(\)/);
  assert.match(settingsView, /settings\.appearance\.syncToggleTitle/);
  assert.match(settingsView, /settings\.appearance\.reset/);
  assert.match(settingsView, /resetAppearanceToDefaults/);
  assert.match(settingsView, /setAppearanceSyncEnabled/);
  assert.match(settingsView, /const cleared = await clearCustomBackground\(\)/);
  assert.match(css.settings, /\.settings-intro--accounts,\s*\.settings-intro--appearance\s*\{\s*flex-wrap:\s*wrap/);
  assert.doesNotMatch(settingsView, /settings\.appearance\.syncNote/);
  assert.doesNotMatch(zh, /"settings\.appearance\.syncNote"/);
  assert.doesNotMatch(en, /"settings\.appearance\.syncNote"/);
  const backgroundTitle = settingsView.indexOf("settings.appearance.background.title");
  const syncTitle = settingsView.indexOf("settings.appearance.syncTitle");
  assert.ok(backgroundTitle > 0 && syncTitle > backgroundTitle);
  assert.match(service, /settingAppearanceSync\s*=\s*"appearance\.sync"/);
});

test("移动端阅读正文在高透明度下仍保持可读", () => {
  assert.match(
    css.base,
    /\.reader-pane\s*\{[^}]*position:\s*absolute;[^}]*background:\s*color-mix\(in srgb, var\(--surface-solid\) 92%, transparent\)/,
  );
  assert.match(css.base, /\.reader-pane\s*\{[^}]*position:\s*absolute;[^}]*backdrop-filter:\s*blur\(26px\)/);
  assert.match(css.base, /\.reader-scroll,\s*\.reader-toolbar,\s*\.mobile-reader-back\s*\{\s*background:\s*transparent/);
});

test("阅读页头部精简并显示具体时间", () => {
  const mailView = read("components/MailView.vue");
  assert.doesNotMatch(mailView, /reader-participants|participant-stack|new-badge/);
  assert.doesNotMatch(css.base, /\.reader-participants|\.participant-stack|\.new-badge/);
  assert.match(
    mailView,
    /<time :datetime="message\.receivedAt">\{\{ fullDate\(message\.receivedAt\) \}\}<\/time>/,
  );
});

test("邮件列表顶栏去掉当前视图并收拢批量已读操作", () => {
  const mailView = read("components/MailView.vue");
  assert.doesNotMatch(mailView, /mail\.currentView/);
  assert.doesNotMatch(mailView, /class="mark-all-read"/);
  assert.doesNotMatch(css.base, /\.mark-all-read/);
  const toolbar = mailView.slice(mailView.indexOf('class="pane-toolbar__actions"'));
  const actions = toolbar.slice(0, toolbar.indexOf('class="mail-view-filters"'));
  assert.match(actions, /supportsMarkAllRead/);
  assert.match(actions, /class="icon-button"/);
  assert.match(actions, /<CheckCheck v-else :size="17" \/>/);
});

test("备份设置页使用项目设计令牌并保持精简", () => {
  const backup = read("components/BackupSettingsPanel.vue");
  const style = backup.slice(backup.indexOf("<style scoped>"));
  assert.match(style, /var\(--surface-raised\)/);
  assert.match(style, /var\(--line\)/);
  assert.match(style, /var\(--radius-md\)/);
  assert.match(style, /var\(--blue\)/);
  assert.doesNotMatch(
    style,
    /--border-subtle|--surface-base|--text-primary|--text-secondary|--text-tertiary|--surface-hover|--shadow-sm/,
  );
});

test("备份设置统一使用右侧开关和全时间选择", () => {
  const backup = read("components/BackupSettingsPanel.vue");
  const template = backup.slice(backup.indexOf("<template>"), backup.lastIndexOf("</template>"));
  assert.doesNotMatch(template, /class="backup-v2__check[\s"]/);
  assert.equal(
    (template.match(/<input[^>]*type="checkbox"/g) ?? []).length,
    (template.match(/class="backup-v2__switch"/g) ?? []).length,
  );
  assert.match(template, /v-model="manual\.allTime"/);
  assert.match(template, /v-if="!manual\.allTime"/);
  assert.match(template, /v-model="schedule\.allTime"/);
  assert.match(template, /v-if="!schedule\.allTime"/);
  assert.doesNotMatch(template, /settings\.backupsV2\.schedule\.timezone/);
  assert.match(backup, /timezone: currentTimezone\(\)/);
});

test("定时备份支持生成、复制和导出随机密钥", () => {
  const backup = read("components/BackupSettingsPanel.vue");
  assert.match(backup, /generateScheduleKey/);
  assert.match(backup, /copyGeneratedKey/);
  assert.match(backup, /downloadGeneratedKey/);
  assert.match(backup, /formatBackupKeyRecord/);
  assert.match(backup, /settings\.backupsV2\.key\.oneTimeHint/);
});

test("移动端 PIN 面板整体下移", () => {
  const pinCss = read("styles-pin.css");
  assert.match(
    pinCss,
    /@media \(max-width: 560px\) \{[\s\S]*?\.pin-stage\s*\{[^}]*padding:\s*clamp\(36px, 13vh, 110px\) 0 18px/,
  );
});

test("移动端侧边栏在高材质透明度下保持可读", () => {
  assert.match(
    css.base,
    /\.sidebar\s*\{[^}]*position:\s*fixed;[^}]*background:\s*color-mix\(in srgb, var\(--surface-solid\) 94%, transparent\)/,
  );
  assert.match(
    css.base,
    /\.sidebar\s*\{[^}]*position:\s*fixed;[^}]*backdrop-filter:\s*blur\(26px\)/,
  );
});

test("邮件页面渐变默认开启", () => {
  const appearance = read("appearance.ts");
  assert.match(
    appearance,
    /mailPageGradient = ref\(localStorage\.getItem\(storageKeys\.mailGradient\) !== "off"\)/,
  );
  assert.match(appearance, /mailPageGradient:\s*profileBoolean\(profile\.mailPageGradient,\s*true\)/);
  assert.match(appearance, /mailPageGradient\.value = true;/);
});

test("手动备份、自动备份与恢复备份默认折叠", () => {
  const backup = read("components/BackupSettingsPanel.vue");
  const template = backup.slice(backup.indexOf("<template>"), backup.lastIndexOf("</template>"));
  assert.equal((template.match(/<details class="backup-v2__(?:panel|upload)">/g) ?? []).length, 3);
  assert.equal((template.match(/<summary /g) ?? []).length, 3);
  assert.doesNotMatch(template, /<details[^>]*\sopen\b/);
  assert.match(template, /backup-v2__chevron/);
  assert.match(backup, /\.backup-v2__panel\[open\] > summary \.backup-v2__chevron/);
});

test("手动同步驱动 Logo 状态并限制同屏 Toast 数量", () => {
  const workspace = read("workspace.ts");
  const logo = read("components/LockableBrandMark.vue");
  const mailView = read("components/MailView.vue");
  const syncService = readFileSync(
    new URL("../internal/service/sync.go", import.meta.url),
    "utf8",
  );

  assert.match(workspace, /const MAX_VISIBLE_TOASTS = 5/);
  assert.match(
    workspace,
    /state\.toasts\.splice\(0, state\.toasts\.length - MAX_VISIBLE_TOASTS\)/,
  );
  assert.match(workspace, /function handleManualSyncEvent/);
  assert.match(workspace, /data\.manual !== true/);
  assert.match(workspace, /"account\.sync\.started"/);
  assert.match(workspace, /"account\.synced"/);
  assert.match(workspace, /"account\.sync\.failed"/);
  assert.match(workspace, /data\.manual === true \? entries\.find/);
  assert.match(workspace, /state\.mailSyncPhase = batch\.failures > 0 \? "error" : "success"/);
  assert.match(workspace, /state\.mailSyncPhase = "idle"/);
  assert.match(workspace, /workspace\.toast\.syncCompleted/);
  assert.match(workspace, /workspace\.toast\.syncFailed/);
  assert.match(mailView, /addToast\(t\("workspace\.toast\.syncStarted"\), "neutral"\)/);
  assert.match(syncService, /"account\.synced", map\[string\]any\{[^}]*"manual": manual/);
  assert.match(syncService, /"account\.sync\.failed", map\[string\]any\{[^}]*"manual": manual/);

  assert.match(logo, /'is-mail-syncing': state\.mailSyncPhase === 'syncing'/);
  assert.match(logo, /'is-mail-sync-success': state\.mailSyncPhase === 'success'/);
  assert.match(logo, /'is-mail-sync-error': state\.mailSyncPhase === 'error'/);
  assert.match(logo, /:aria-busy="state\.mailSyncPhase === 'syncing'"/);

  assert.match(css.base, /\.brand-lock-mark\.is-mail-syncing::before\s*\{[^}]*brand-sync-ring/);
  assert.match(css.base, /\.brand-lock-mark\.is-mail-syncing \.brand-lock-mark__brand\s*\{[^}]*brand-sync-breathe/);
  assert.match(css.base, /@keyframes brand-sync-success-pop/);
  assert.match(css.base, /@keyframes brand-sync-error-settle/);
  const reducedMotion = css.base.slice(css.base.indexOf("@media (prefers-reduced-motion: reduce)"));
  assert.match(
    reducedMotion,
    /\.brand-lock-mark\.is-mail-syncing::before,[\s\S]*?animation:\s*none/,
  );
});
