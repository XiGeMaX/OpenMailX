const ICONS = {
  mail: '<rect x="3" y="5" width="18" height="14" rx="3"/><path d="m4 7 8 6 8-6"/>',
  calendar: '<rect x="3" y="5" width="18" height="16" rx="3"/><path d="M8 3v4M16 3v4M3 10h18"/><path d="M8 14h3M8 17h7"/>',
  users: '<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75"/>',
  tasks: '<rect x="4" y="4" width="16" height="16" rx="3"/><path d="m8 10 2 2 4-4M8 16h7"/>',
  sparkles: '<path d="m12 3-1.2 3.3L7.5 7.5l3.3 1.2L12 12l1.2-3.3 3.3-1.2-3.3-1.2L12 3Z"/><path d="m18.5 13-.7 1.8-1.8.7 1.8.7.7 1.8.7-1.8 1.8-.7-1.8-.7-.7-1.8ZM6.5 14l-.8 2.2-2.2.8 2.2.8.8 2.2.8-2.2 2.2-.8-2.2-.8L6.5 14Z"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  inbox: '<path d="M4 4h16v16H4z"/><path d="M4 13h5l2 3h2l2-3h5"/>',
  send: '<path d="m22 2-7 20-4-9-9-4Z"/><path d="M22 2 11 13"/>',
  chevron: '<path d="m9 18 6-6-6-6"/>',
  more: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .34 1.88l.06.06-2.83 2.83-.06-.06a1.7 1.7 0 0 0-1.88-.34 1.7 1.7 0 0 0-1.03 1.56V21h-4v-.09A1.7 1.7 0 0 0 8.95 19.4a1.7 1.7 0 0 0-1.88.34l-.06.06-2.83-2.83.06-.06A1.7 1.7 0 0 0 4.58 15 1.7 1.7 0 0 0 3 14H3v-4h.09A1.7 1.7 0 0 0 4.6 8.95a1.7 1.7 0 0 0-.34-1.88l-.06-.06 2.83-2.83.06.06A1.7 1.7 0 0 0 9 4.58 1.7 1.7 0 0 0 10 3V3h4v.09A1.7 1.7 0 0 0 15.05 4.6a1.7 1.7 0 0 0 1.88-.34l.06-.06 2.83 2.83-.06.06A1.7 1.7 0 0 0 19.42 9 1.7 1.7 0 0 0 21 10h.09v4H21a1.7 1.7 0 0 0-1.6 1Z"/>',
  lock: '<rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3M12 14v3"/>',
  shield: '<path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10Z"/><path d="m9 12 2 2 4-4"/>',
  check: '<path d="m5 12 4 4 10-10"/>',
  checkCircle: '<circle cx="12" cy="12" r="9"/><path d="m8 12 2.5 2.5L16 9"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  star: '<path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2-5.6-2.9-5.6 2.9 1.1-6.2L3 9.6l6.2-.9Z"/>',
  paperclip: '<path d="m21 11.5-9.2 9.2a6 6 0 0 1-8.5-8.5l10-10a4 4 0 0 1 5.7 5.7l-10.1 10a2 2 0 0 1-2.8-2.8l9.2-9.2"/>',
  filter: '<path d="M4 5h16M7 12h10M10 19h4"/>',
  arrow: '<path d="M19 12H5M11 18l-6-6 6-6"/>',
  archive: '<path d="M4 7h16v13H4zM3 4h18v3H3zM9 11h6"/>',
  trash: '<path d="M4 7h16M9 7V4h6v3M6 7l1 14h10l1-14M10 11v6M14 11v6"/>',
  flag: '<path d="M5 21V4M5 5h11l-2 4 2 4H5"/>',
  wifi: '<path d="M5 10a11 11 0 0 1 14 0M8 13a6.5 6.5 0 0 1 8 0M10.5 16a2.5 2.5 0 0 1 3 0"/><circle cx="12" cy="19" r=".8" fill="currentColor" stroke="none"/>',
  signal: '<path d="M5 18v-3M10 18v-6M15 18V8M20 18V4"/>',
  battery: '<rect x="3" y="7" width="16" height="10" rx="2"/><path d="M22 10v4M6 10h9v4H6z" fill="currentColor" stroke="none"/>',
  database: '<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v6c0 1.7 3.6 3 8 3s8-1.3 8-3V5M4 11v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"/>',
  key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 9-9M16 7l3 3M14 9l2 2"/>',
  server: '<rect x="4" y="4" width="16" height="6" rx="2"/><rect x="4" y="14" width="16" height="6" rx="2"/><path d="M8 7h.01M8 17h.01M12 7h4M12 17h4"/>',
  translate: '<path d="M4 5h8M8 3v2c0 4-2 7-5 9M6 8c1.5 3 3.5 5 6 6M14 19l4-10 4 10M15.5 16h5"/>',
  pen: '<path d="m4 20 4.5-1 10-10a2.8 2.8 0 0 0-4-4l-10 10L4 20Z"/><path d="m13 6 4 4"/>',
};

function icon(name, size = 18, stroke = 1.8) {
  return `<svg viewBox="0 0 24 24" width="${size}" height="${size}" fill="none" stroke="currentColor" stroke-width="${stroke}" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[name] || ICONS.mail}</svg>`;
}

const FEATURES = [
  {
    accent: "blue",
    kicker: "统一收件箱",
    line1: "所有来信",
    line2: "一眼看清",
    sub: "多个邮箱，一处安静处理。<br>重要邮件不再散落。",
    field: "INBOX",
    phoneField: "MAIL",
    noteIcon: "inbox",
    note: "所有账户 · 一处处理",
    noteSub: "统一收件箱",
  },
  {
    accent: "teal",
    kicker: "邮件助手",
    line1: "长邮件",
    line2: "先看重点",
    sub: "整封邮件一键译成中文，<br>原文与译文并排保留。",
    field: "ASSIST",
    phoneField: "AI",
    noteIcon: "translate",
    note: "整封邮件已翻译",
    noteSub: "中文译文 · 原文保留",
  },
  {
    accent: "amber",
    kicker: "日历",
    line1: "从邮件",
    line2: "到日程",
    sub: "把邮件里的时间与安排，<br>自然连成清晰的一天。",
    field: "CALENDAR",
    phoneField: "DAY",
    noteIcon: "calendar",
    note: "已加入日历",
    noteSub: "来自邮件 · 12 月 21 日",
  },
  {
    accent: "coral",
    kicker: "任务",
    line1: "把待办",
    line2: "留在手边",
    sub: "工作与个人分开整理，<br>每一件小事都有归处。",
    field: "TODAY",
    phoneField: "TASKS",
    noteIcon: "tasks",
    note: "2 个任务清单",
    noteSub: "工作与个人，各自清楚",
  },
  {
    accent: "green",
    kicker: "本地优先",
    line1: "本地优先",
    line2: "边界清楚",
    sub: "MCP 与 REST 分级授权，<br>只读、增量与完全控制清楚可控。",
    field: "PRIVATE",
    phoneField: "SAFE",
    noteIcon: "shield",
    note: "三档权限",
    noteSub: "MCP 与 REST · 本机授权",
  },
];

function brandLockup(device) {
  return `<div class="brand-lockup">
    <img class="brand-icon" src="../brand/web/icon-512.png" alt="">
    <img class="brand-wordmark" src="../brand/variants/openmailx-wordmark-black.svg" alt="OpenMailX">
  </div>`;
}

function sidebar(active) {
  return `<aside class="ui-sidebar">
    <img class="ui-logo" src="../brand/variants/openmailx-horizontal-white.svg" alt="OpenMailX">
    <div class="ui-compose">${icon("pen", 18)}<span>写邮件</span></div>
    <nav class="ui-nav">
      ${[
        ["mail", "邮件", "inbox"],
        ["calendar", "日历", "calendar"],
        ["users", "联系人", "users"],
        ["tasks", "任务", "tasks"],
      ].map(([id, label, ico]) => `<div class="ui-nav-item ${active === id ? "active" : ""}">${icon(ico, 18)}<span>${label}</span></div>`).join("")}
    </nav>
    <div class="ui-sidebar-spacer"></div>
    <div class="ui-account"><span class="ui-avatar">澄</span><span><b>澄明工作室</b><br>本地工作区</span></div>
  </aside>`;
}

function uiToolbar(title, subtitle, tools = "inbox") {
  let right = "";
  if (tools === "inbox") {
    right = `<div class="ui-search">${icon("search", 15)}<span>搜索邮件</span></div><div class="ui-icon-button">${icon("filter", 17)}</div>`;
  } else if (tools === "calendar") {
    right = `<div class="ui-icon-button">${icon("chevron", 17)}</div><div class="ui-primary-button">${icon("plus", 15)}新建日程</div>`;
  } else if (tools === "tasks") {
    right = `<div class="ui-primary-button">${icon("plus", 15)}新建任务</div>`;
  } else if (tools === "security") {
    right = `<div class="status-pill"><i></i>仅本机可用</div>`;
  }
  return `<header class="ui-toolbar">
    <div class="ui-title"><h2>${title}</h2><p>${subtitle}</p></div>
    <div class="ui-tools">${right}</div>
  </header>`;
}

function messageRow(initial, color, sender, time, subject, preview, active = false, unread = true) {
  return `<div class="message-row ${active ? "active" : ""}">
    <div class="message-avatar ${color}">${initial}</div>
    <div class="message-copy">
      <div class="message-sender"><span>${sender}</span><time>${time}</time></div>
      <div class="message-subject">${subject}</div>
      <div class="message-preview">${preview}</div>
    </div>
    ${unread ? '<i class="unread-dot"></i>' : ""}
  </div>`;
}

function inboxMain(withAi) {
  const list = [
    messageRow("林", "", "林夏", "12 分钟", "周五发布稿，已整理好", "我把最后一轮反馈放进定稿了，想请你…", true),
    messageRow("研", "teal", "产品研究组", "38 分钟", "用户访谈摘要与下一步", "三条高频反馈已经合并，重点在…", false),
    messageRow("周", "amber", "周屿", "2 小时", "周末的展览，一起去看？", "听说新展周六开幕，下午三点…", false, false),
    messageRow("行", "green", "行程助手", "昨天", "下周出行的确认信息", "车票与酒店确认单都在这封邮件里。", false, false),
    messageRow("阅", "coral", "阅读清单", "昨天", "十二月值得慢慢读的七篇", "从一封安静的周报开始这个周末。", false, false),
  ].join("");

  const aiCard = withAi ? `<div class="ai-summary">
    <div class="ai-summary-head"><span class="spark">${icon("sparkles", 15)}</span><span>AI 摘要</span></div>
    <ul>
      <li>${icon("checkCircle", 13)}<span>发布稿已完成最后一轮修改</span></li>
      <li>${icon("checkCircle", 13)}<span>希望你在中午前读一遍并补充两条建议</span></li>
      <li>${icon("checkCircle", 13)}<span>附件中有可继续编辑的定稿</span></li>
    </ul>
    <div class="ai-actions">
      <span class="ai-action primary">${icon("pen", 13)}生成回复</span>
      <span class="ai-action">${icon("translate", 13)}翻译邮件</span>
    </div>
  </div>` : "";

  return `<div class="ui-workspace">
    ${uiToolbar("统一收件箱", withAi ? "阅读邮件 · 林夏" : "3 个账户 · 8 封未读", "inbox")}
    <div class="ui-scroll">
      <div class="ui-account-tabs">
        <span class="ui-account-tab active"><i></i>所有账户</span>
        <span class="ui-account-tab"><i style="color:#0f8f88"></i>工作</span>
        <span class="ui-account-tab"><i style="color:#eea63d"></i>个人</span>
        <span class="ui-account-tab"><i style="color:#e96d5b"></i>团队</span>
      </div>
      <div class="inbox-layout ${withAi ? "has-ai" : ""}" style="height:calc(100% - 56px)">
        <div class="message-list"><div class="list-caption"><span>今天的邮件</span><span>最新优先</span></div>${list}</div>
        <article class="reader">
          <div class="reader-meta"><span>收件箱 · 工作</span><span class="status-pill"><i></i>已同步</span></div>
          <h3>周五发布稿，已整理好</h3>
          <div class="sender-line"><div class="message-avatar">林</div><div><b>林夏</b><span>发给 我 · 澄明工作室</span></div></div>
          ${aiCard}
          <div class="reader-body">
            <p>嗨，我把最后一轮反馈放进定稿了。开头更安静，重点也更容易扫读，整篇的节奏现在更稳。</p>
            ${withAi ? "" : '<p>想请你在中午前读一遍。如果有两条关于最近项目的建议，也欢迎直接补在稿子里。</p>'}
            <p>林夏</p>
          </div>
          <div class="attachment"><span class="attachment-icon">${icon("paperclip", 16)}</span><div><b>周五发布稿-终稿.pdf</b><span>728 KB · PDF</span></div></div>
          <div class="reply-strip"><span>回复 林夏…</span><span>${icon("send", 16)}</span></div>
        </article>
      </div>
    </div>
  </div>`;
}

function calendarMain() {
  const days = [
    ["30", "muted", ""], ["1", "", ""], ["2", "", ""], ["3", "", ""], ["4", "", ""], ["5", "", ""], ["6", "muted", ""],
    ["7", "", ""], ["8", "", ""], ["9", "", ""], ["10", "", ""], ["11", "", ""], ["12", "", ""], ["13", "muted", ""],
    ["14", "", ""], ["15", "", ""], ["16", "", ""], ["17", "", ""], ["18", "", ""], ["19", "", '<span class="event-chip">10:00 发布评审</span><span class="event-chip teal">15:30 设计同步</span>'], ["20", "muted", ""],
    ["21", "today", '<span class="event-chip">10:00 发布评审</span><span class="event-chip teal">14:30 用户访谈</span>'], ["22", "", '<span class="event-chip amber">16:00 电话沟通</span>'], ["23", "", '<span class="event-chip coral">19:30 展览</span>'], ["24", "muted", ""], ["25", "muted", ""], ["26", "muted", ""], ["27", "muted", ""],
    ["28", "", ""], ["29", "", ""], ["30", "", ""], ["31", "", ""], ["1", "muted", ""], ["2", "muted", ""], ["3", "muted", ""],
  ].map(([num, cls, events]) => `<div class="day-cell ${cls}"><span class="day-number">${num}</span>${events}</div>`).join("");

  return `<div class="ui-workspace">
    ${uiToolbar("日历", "2026 年 12 月", "calendar")}
    <div class="ui-scroll calendar-page">
      <div class="calendar-top">
        <div class="calendar-month"><b>2026 年 12 月</b><span>第 52 周</span></div>
        <span class="status-pill"><i></i>工作与个人已合并显示</span>
      </div>
      <div class="calendar-body">
        <div class="month-grid">
          <div class="weekday-row"><div>一</div><div>二</div><div>三</div><div>四</div><div>五</div><div>六</div><div>日</div></div>
          <div class="day-grid">${days}</div>
        </div>
        <aside class="agenda">
          <div class="agenda-kicker">所选日期</div>
          <h4>12 月 21 日</h4>
          <div class="agenda-item" style="--agenda-color:#2563d9"><time>10:00 – 11:00</time><b>发布评审</b><span>澄明工作室 · 会议室</span></div>
          <div class="agenda-item" style="--agenda-color:#0f8f88"><time>14:30 – 15:15</time><b>用户访谈</b><span>线上会议</span></div>
          <div class="agenda-item" style="--agenda-color:#eea63d"><time>16:00 – 16:30</time><b>电话沟通</b><span>个人</span></div>
          <div class="from-mail">${icon("mail", 14)}<span>由邮件添加到日历</span></div>
        </aside>
      </div>
    </div>
  </div>`;
}

function taskRow(done, title, detail, due = "") {
  return `<div class="task-row">
    <span class="task-check ${done ? "done" : ""}">${done ? icon("check", 12) : ""}</span>
    <div class="task-copy"><b>${title}</b><span>${detail}</span></div>
    ${due ? `<time>${due}</time>` : ""}
  </div>`;
}

function tasksMain() {
  return `<div class="ui-workspace">
    ${uiToolbar("任务", "今天 · 2 个清单", "tasks")}
    <div class="ui-scroll tasks-page">
      <div class="task-summary">
        <div class="summary-main"><span class="progress-ring"></span><div><b>今天，还剩 5 件小事</b><span>已经完成 6 件，节奏刚刚好</span></div></div>
        <div class="summary-small"><b class="num">2</b><span>工作清单</span></div>
        <div class="summary-small"><b class="num">3</b><span>个人清单</span></div>
      </div>
      <div class="task-group">
        <div class="task-group-title"><span>澄明工作室</span><span>2 / 5 已完成</span></div>
        ${taskRow(false, "为周四预订小会议室", "发布评审 · 10:00", "今天")}
        ${taskRow(false, "把发布说明发给林夏", "补上关于项目的那一段", "中午")}
        ${taskRow(true, "复核搜索框清空后的键盘焦点", "无障碍检查", "")}
      </div>
      <div class="task-group">
        <div class="task-group-title"><span>个人</span><span>1 / 3 已完成</span></div>
        ${taskRow(false, "确认周日家庭晚餐", "给妈妈回一条消息", "今天")}
        ${taskRow(false, "整理去里斯本要带的书", "先从书桌最上面三本开始", "周六")}
      </div>
    </div>
  </div>`;
}

function securityMain() {
  return `<div class="ui-workspace">
    ${uiToolbar("隐私与自动化", "数据边界 · 本机控制", "security")}
    <div class="ui-scroll security-page">
      <div class="security-hero">
        <span class="shield-mark">${icon("shield", 32)}</span>
        <div><h3>你的数据，留在你的设备上</h3><p>邮箱、附件、日历与任务保存在本机加密工作区。</p></div>
        <span class="local-pill"><i></i>仅本机</span>
      </div>
      <div class="security-grid">
        <div class="security-card"><div class="security-card-label">${icon("database", 17)}完整数据库</div><b>SQLCipher 4 加密</b><p>邮件、任务、日历与授权记录统一加密保存。</p></div>
        <div class="security-card"><div class="security-card-label">${icon("key", 17)}敏感字段</div><b>AES-256-GCM 封装</b><p>邮箱密码、令牌与 AI Key 再经过独立加密。</p></div>
      </div>
      <div class="permission-panel">
        <div class="permission-head"><span>AI 与自动化权限</span><span>当前：基础</span></div>
        <div class="permission-row"><div><b>读取近 30 天邮件</b><small>只在你授权的账户范围内</small></div><span class="permission-state">${icon("check", 12)}允许</span></div>
        <div class="permission-row"><div><b>创建回复草稿</b><small>模型不能替你直接发送</small></div><span class="permission-state">${icon("check", 12)}允许</span></div>
        <div class="permission-row"><div><b>发送邮件与修改日程</b><small>高风险动作进入桌面审批</small></div><span class="permission-state approve">${icon("clock", 12)}需审批</span></div>
      </div>
    </div>
  </div>`;
}

function desktopApp(index) {
  if (index === 0) return `<div class="app-ui">${sidebar("mail")}${inboxMain(false)}</div>`;
  if (index === 1) return `<div class="app-ui">${sidebar("mail")}${inboxMain(true)}</div>`;
  if (index === 2) return `<div class="app-ui">${sidebar("calendar")}${calendarMain()}</div>`;
  if (index === 3) return `<div class="app-ui">${sidebar("tasks")}${tasksMain()}</div>`;
  return `<div class="app-ui">${sidebar("settings")}${securityMain()}</div>`;
}

function mobileHeader(title, subtitle, trailing = "plus") {
  return `<div class="mobile-status"><span>9:41</span><span class="status-icons">${icon("signal", 14)}${icon("wifi", 14)}${icon("battery", 16)}</span></div>
  <header class="mobile-header">
    <div class="mobile-title"><h2>${title}</h2><p>${subtitle}</p></div>
    <span class="mobile-round-button ${trailing === "plus" ? "primary" : ""}">${icon(trailing, 20)}</span>
  </header>`;
}

function mobileMailCard(initial, color, sender, time, subject, preview, active = false, unread = true) {
  return `<div class="mobile-mail-card ${active ? "active" : ""}">
    <div class="message-avatar ${color}">${initial}</div>
    <div class="message-copy"><div class="message-sender"><span>${sender}</span><time>${time}</time></div><div class="message-subject">${subject}</div><div class="message-preview">${preview}</div></div>
    ${unread ? '<i class="unread-dot"></i>' : ""}
  </div>`;
}

function phoneApp(index) {
  if (index === 0) {
    return `<div class="mobile-ui">
      ${mobileHeader("统一收件箱", "3 个账户 · 8 封未读", "search")}
      <div class="mobile-content">
        <div class="mobile-tabs"><span class="mobile-tab active"><i></i>所有账户</span><span class="mobile-tab"><i style="color:#0f8f88"></i>工作</span><span class="mobile-tab"><i style="color:#eea63d"></i>个人</span></div>
        ${mobileMailCard("林", "", "林夏", "12 分钟", "周五发布稿，已整理好", "我把最后一轮反馈放进定稿了，想请你…", true)}
        ${mobileMailCard("研", "teal", "产品研究组", "38 分钟", "用户访谈摘要与下一步", "三条高频反馈已经合并，重点在…")}
        ${mobileMailCard("周", "amber", "周屿", "2 小时", "周末的展览，一起去看？", "听说新展周六开幕，下午三点…", false, false)}
        ${mobileMailCard("行", "green", "行程助手", "昨天", "下周出行的确认信息", "车票与酒店确认单都在这封邮件里。", false, false)}
      </div>
    </div>`;
  }

  if (index === 1) {
    return `<div class="mobile-ui">
      ${mobileHeader("邮件助手", "摘要与回复", "arrow")}
      <div class="mobile-content">
        <div class="mobile-detail-card">
          <div class="mobile-detail-meta"><span>收件箱 · 工作</span><span class="status-pill"><i></i>已同步</span></div>
          <h3>周五发布稿，已整理好</h3>
          <div class="mobile-sender"><div class="message-avatar">林</div><div><b>林夏</b><span>发给 我 · 12 分钟前</span></div></div>
        </div>
        <div class="mobile-ai-card">
          <div class="ai-summary-head"><span class="spark">${icon("sparkles", 17)}</span><span>AI 摘要</span></div>
          <ul>
            <li>${icon("checkCircle", 15)}<span>发布稿已完成最后一轮修改</span></li>
            <li>${icon("checkCircle", 15)}<span>请在中午前读一遍，并补充两条建议</span></li>
            <li>${icon("checkCircle", 15)}<span>附件中有可继续编辑的定稿</span></li>
          </ul>
          <div class="mobile-ai-actions"><span class="ai-action primary">${icon("pen", 14)}生成回复</span><span class="ai-action">${icon("translate", 14)}翻译邮件</span></div>
        </div>
        <article class="mobile-detail-card">
          <div class="mobile-mail-body" style="margin-top:0">
            <p>嗨，我把最后一轮反馈放进定稿了。开头更安静，重点也更容易扫读，整篇的节奏现在更稳。</p>
            <p>想请你在中午前读一遍。如果有两条关于最近项目的建议，也欢迎直接补在稿子里。</p>
            <p style="margin-bottom:0">林夏</p>
          </div>
          <div class="attachment" style="width:100%;margin-top:18px"><span class="attachment-icon">${icon("paperclip", 17)}</span><div><b>周五发布稿-终稿.pdf</b><span>728 KB · PDF</span></div></div>
        </article>
      </div>
    </div>`;
  }

  if (index === 2) {
    return `<div class="mobile-ui">
      ${mobileHeader("日历", "2026 年 12 月", "plus")}
      <div class="mobile-content">
        <div class="week-strip">
          <div class="week-day"><span>周五</span><b>18</b></div><div class="week-day"><span>周六</span><b>19</b></div><div class="week-day"><span>周日</span><b>20</b></div><div class="week-day active"><span>周一</span><b>21</b></div><div class="week-day"><span>周二</span><b>22</b></div>
        </div>
        <div class="mobile-section-title"><span>今天的安排</span><span>3 项</span></div>
        <div class="mobile-event" style="--event-color:#2563d9"><time>10:00 – 11:00</time><b>发布评审</b><span>澄明工作室 · 会议室</span></div>
        <div class="mobile-event" style="--event-color:#0f8f88"><time>14:30 – 15:15</time><b>用户访谈</b><span>线上会议</span></div>
        <div class="mobile-event" style="--event-color:#eea63d"><time>16:00 – 16:30</time><b>电话沟通</b><span>个人</span></div>
        <div class="mobile-section-title" style="margin-top:18px"><span>稍后</span><span>本周</span></div>
        <div class="mobile-event" style="--event-color:#e96d5b"><time>周三 · 19:30</time><b>一起去看新展</b><span>城市美术馆</span></div>
        <div class="mobile-from-mail">${icon("mail", 18)}<span>由邮件添加到日历</span></div>
      </div>
    </div>`;
  }

  if (index === 3) {
    const mobileTask = (done, title, detail, due = "") => `<div class="mobile-task-row"><span class="task-check ${done ? "done" : ""}">${done ? icon("check", 15) : ""}</span><div><b>${title}</b><span>${detail}</span></div>${due ? `<time>${due}</time>` : ""}</div>`;
    return `<div class="mobile-ui">
      ${mobileHeader("任务", "今天 · 还剩 5 件", "plus")}
      <div class="mobile-content">
        <div class="mobile-task-summary"><span class="progress-ring"></span><div><h3>今天，还剩 5 件小事</h3><p>已经完成 6 件，节奏刚刚好</p></div></div>
        <div class="mobile-task-group"><div class="mobile-task-group-title"><span>澄明工作室</span><span>2 / 5 已完成</span></div>
          ${mobileTask(false, "为周四预订小会议室", "发布评审 · 10:00", "今天")}
          ${mobileTask(false, "把发布说明发给林夏", "补上关于项目的那一段", "中午")}
          ${mobileTask(true, "复核搜索框清空后的键盘焦点", "无障碍检查")}
        </div>
        <div class="mobile-task-group"><div class="mobile-task-group-title"><span>个人</span><span>1 / 3 已完成</span></div>
          ${mobileTask(false, "确认周日家庭晚餐", "给妈妈回一条消息", "今天")}
          ${mobileTask(false, "整理去里斯本要带的书", "先从书桌最上面三本开始", "周六")}
        </div>
      </div>
    </div>`;
  }

  return `<div class="mobile-ui">
    ${mobileHeader("隐私与自动化", "数据边界 · 本机控制", "lock")}
    <div class="mobile-content">
      <span class="mobile-shield">${icon("shield", 46)}</span>
      <div class="mobile-security-intro"><h3>你的数据，留在设备上</h3><p>本机加密工作区 · 仅本机可用</p></div>
      <div class="mobile-security-card green"><div class="security-card-label">${icon("database", 17)}完整数据库</div><b>SQLCipher 4 加密</b><p>邮件、任务、日历与授权记录统一加密保存。</p></div>
      <div class="mobile-security-card"><div class="security-card-label">${icon("key", 17)}敏感字段</div><b>AES-256-GCM 封装</b><p>邮箱密码、令牌与 AI Key 再经过独立加密。</p></div>
      <div class="mobile-security-card">
        <div class="security-card-label">${icon("server", 17)}AI 与自动化权限 · 基础</div>
        <div class="mobile-permission"><div><b>读取近 30 天邮件</b><small>仅限已授权账户</small></div><span class="permission-state">${icon("check", 12)}允许</span></div>
        <div class="mobile-permission"><div><b>创建回复草稿</b><small>模型不能直接发送</small></div><span class="permission-state">${icon("check", 12)}允许</span></div>
        <div class="mobile-permission"><div><b>发送与修改日程</b><small>高风险动作需审批</small></div><span class="permission-state approve">${icon("clock", 12)}需审批</span></div>
      </div>
    </div>
  </div>`;
}

function featureNote(feature, index) {
  const extra = [
    "",
    "",
    "",
    "",
    "",
  ][index];
  return `<div class="feature-note">
    <span class="note-icon">${icon(feature.noteIcon, 22)}</span>
    <span>${feature.note}${extra}<small>${feature.noteSub}</small></span>
  </div>`;
}

function renderPanel(device, feature, index) {
  const isPhone = device === "phone";
  const shot = `${String(index + 1).padStart(2, "0")}.png`;
  const app = `<img class="real-app-shot" src="./assets/real/${device}/${shot}" alt="" draggable="false">`;
  const fieldWord = isPhone ? feature.phoneField : feature.field;
  return `<section class="panel accent-${feature.accent}">
    <div class="copy">
      ${brandLockup(device)}
      <div class="kicker">${String(index + 1).padStart(2, "0")} / ${feature.kicker}</div>
      <h1 class="headline">${feature.line1}<br><span class="emphasis">${feature.line2}</span></h1>
      <p class="subline">${feature.sub}</p>
      ${isPhone ? "" : '<div class="trust-line"><span>本地优先</span><i class="dot"></i><span>数据加密</span><i class="dot"></i><span>开放接口</span></div>'}
    </div>
    <div class="visual-field">
      <span class="field-word">${fieldWord}</span>
      <i class="field-orbit field-orbit--one"></i>
      <i class="field-orbit field-orbit--two"></i>
    </div>
    <div class="product-wrap">${app}</div>
    ${featureNote(feature, index)}
  </section>`;
}

function mount() {
  const body = document.body;
  const device = body.dataset.device || "desktop";
  body.classList.add(`device-${device}`);
  const stage = document.getElementById("stage");
  stage.innerHTML = FEATURES.map((feature, index) => renderPanel(device, feature, index)).join("");
  document.documentElement.dataset.ready = "true";
}

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", mount);
} else {
  mount();
}
