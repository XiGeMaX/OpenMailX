# OpenMailX 三端宣传图

本目录包含桌面、手机、平板三套宣传图，每套 5 张，共 15 张。三端使用同一组产品卖点、品牌色、字体与信息层级；界面画面直接来自真实 OpenMailX Vue 前端，通过 `--demo` 演示工作区生成，再嵌入各终端独立构图的营销版式。

打开 [`preview/index.html`](preview/index.html) 可并排预览全部成图并点击查看原图。

## 成图尺寸

| 终端 | 数量 | 尺寸 | 目录 |
| --- | ---: | --- | --- |
| 桌面 | 5 | 1920 × 1080 px | `exports/desktop/01.png` 至 `05.png` |
| 手机 | 5 | 750 × 1624 px | `exports/phone/01.png` 至 `05.png` |
| 平板 | 5 | 1600 × 1200 px | `exports/tablet/01.png` 至 `05.png` |

全部文件为 8-bit RGB PNG，无 Alpha 通道。

## 统一故事板

| # | 角色 | 主标题 | 辅助文案 | 展示界面 |
| --- | --- | --- | --- | --- |
| 1 | 吸引注意 | 所有来信，一眼看清 | 多个邮箱，一处安静处理。重要邮件不再散落。 | 多账户统一收件箱、邮件列表与阅读窗格 |
| 2 | 解释核心能力 | 长邮件，先看重点 | 整封邮件一键译成中文，原文与译文并排保留。 | 真实邮件中文译文与翻译操作 |
| 3 | 展示第二项收益 | 从邮件，到日程 | 把邮件里的时间与安排，自然连成清晰的一天。 | 月视图、当日议程与邮件转日程提示 |
| 4 | 展示第三项收益 | 把待办，留在手边 | 工作与个人分开整理，每一件小事都有归处。 | 今日进度、工作清单与个人清单 |
| 5 | 建立信任 | 本地优先，边界清楚 | MCP 与 REST 分级授权，只读、增量与完全控制清楚可控。 | MCP/REST 三档权限、本地端点与授权范围 |

## 视觉系统

- 品牌主色采用官方 Open Blue `#2563D9` 与 Mist `#F3F6FB`；五张图分别加入蓝、青绿、琥珀、珊瑚与深绿功能色，保持统一而不落入单一色相。
- 品牌区始终使用 `brand/web/icon-512.png` 官方蓝色应用图标与 `brand/variants/openmailx-wordmark-black.svg` 官方字标，未重绘、改色、拉伸或倾斜标识。
- 桌面与平板为横屏版式，手机为竖屏版式；三端均使用独立构图和控件尺寸，不是同一张图的比例裁切。
- 营销标题采用品牌文档允许的 Manrope 与技术规格中的系统中文无衬线字体组合。
- 应用界面由真实 OpenMailX Vue 前端与 `--demo` 演示工作区直接截图，包含统一收件箱、整封邮件中文翻译、日历、任务及 MCP/REST 权限设置。演示姓名、邮件、日程和任务由仓库内的演示数据生成。
- 原始界面截图以 2× DPR 保存在 `assets/real/`，桌面、手机、平板分别对应 `1040 × 820`、`640 × 1038`、`934 × 924` CSS 视口，与营销版式中的界面容器比例一致。
- 未使用人物、手部、吉祥物或其他有机生成素材，因此不需要外部图像生成服务。

## 文件结构

```text
app-store-screenshots/
├── desktop.html
├── phone.html
├── tablet.html
├── shared.css
├── app.css
├── render.js
├── capture-real.js
├── assets/real/
│   ├── desktop/01.png … 05.png
│   ├── phone/01.png … 05.png
│   ├── tablet/01.png … 05.png
│   └── manifest.json
├── preview/index.html
├── exports/
│   ├── desktop/01.png … 05.png
│   ├── phone/01.png … 05.png
│   └── tablet/01.png … 05.png
├── captions.md
└── README.md
```

## 重新导出

导出脚本来自 `app-store-screenshots` 技能。若当前环境没有将 Playwright 暴露给脚本，可把 `NODE_PATH` 指向本机已安装 Playwright 的 `node_modules` 目录：

```sh
cd app-store-screenshots

NODE_PATH=/path/to/node_modules node /path/to/export.js desktop.html exports/desktop 1920x1080 --wait 1200 --no-gl
NODE_PATH=/path/to/node_modules node /path/to/export.js phone.html exports/phone 750x1624 --wait 1200 --no-gl
NODE_PATH=/path/to/node_modules node /path/to/export.js tablet.html exports/tablet 1600x1200 --wait 1200 --no-gl
```

每次改动 `shared.css`、`app.css` 或 `render.js` 后应重新导出三套图片，并至少检查每套的 01 缩略图、最长副标题所在页面和最后一页。

若要重新截取真实界面，先启动 `go run . serve --demo`，准备一个有效的 `openmailx-user-session` 令牌，然后运行：

```sh
OPENMAILX_BASE_URL=http://127.0.0.1:8876 \
OPENMAILX_USER_SESSION="<session-token>" \
NODE_PATH=/path/to/node_modules \
node capture-real.js
```

脚本会输出三端各 5 张原始界面截图，并在 `assets/real/manifest.json` 记录视口与生成时间。
