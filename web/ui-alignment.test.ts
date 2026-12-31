import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const read = (name: string) => readFileSync(new URL(`./src/${name}`, import.meta.url), "utf8");
const css = {
  base: read("styles.css"),
  unified: read("styles-unified.css"),
  controls: read("styles-controls.css"),
  settings: read("styles-settings.css"),
  modules: read("styles-modules.css"),
  auth: read("styles-auth.css"),
};
const all = Object.values(css).join("\n");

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
  assert.match(css.auth, /\.gateway-login-primary__arrow\s*\{[^}]*margin-inline-start:\s*auto/);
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
