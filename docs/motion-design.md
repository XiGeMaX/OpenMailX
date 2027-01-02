# OpenMailX 动效设计规范

本文定义 OpenMailX 前端动效的统一语言、技术边界与验收方式。所有新增或调整动画的界面都应先复用 `web/src/motion.ts` 与 `web/src/styles-motion.css` 中的令牌，再按本文选择交互动效类型。

## 设计原则

1. **动效解释状态变化**：动画只用于表达选中、展开、切换、进入、退出和拖动回弹，不用持续运动吸引注意。
2. **空间关系连续**：同一组选项卡共用一个滑块；内容面板从触发它的位置展开；前后方向切换使用一致的方向感。
3. **可中断、可逆**：反复点击展开或切换时，动画从当前视觉状态继续，不等待旧状态播完，也不让布局先跳变再补动画。
4. **安静而清晰**：桌面端以短促反馈为主，只有抽屉、面板和手势回弹使用较明显的弹簧；不使用无意义的弹跳、漂浮和装饰性旋转。
5. **无障碍与性能优先**：尊重系统“减少动态效果”和应用内动效开关；优先动画化 `transform`、`opacity`、`filter` 与受控的 `height: auto`。

## 技术架构

前端使用 `motion-v` 2.4.4 作为唯一 JavaScript 动效运行时。

- 根组件使用 `MotionConfig`，把应用内“减少动态效果”映射为 `reducedMotion="always"`，其余情况使用 `reducedMotion="user"`，同时响应系统偏好。
- 根组件使用 `LazyMotion` 并按需加载 `domMax`，开启 `strict`；组件内部使用 `m` 命名空间，不直接引入完整的 `motion` 组件集合。
- 命令式手势与弹层动画统一从 `motion-v` 导入 `animate()`，不再使用旧的 `motion` 包。
- `motion-v` 固定为 2.4.4，并显式固定兼容 Node.js 20 的 `@vueuse/core` 13.9.0，避免自动安装的新版 peer dependency 抬高构建环境要求。
- 根元素使用 CSS `zoom` 实现界面缩放时，所有参与布局投影、滚动投影或手势的 `m.*` 节点都通过 `transformPagePoint="motionPointFromViewport"` 把 WebKit 返回的视觉坐标换算回布局坐标。`motion-v` 2.4.4 不会转发 `MotionConfig` 上的 `transformPagePoint`，且属性名必须保持 camelCase。
- 复杂进入、退出、共享布局和高度动画由 Motion 驱动；简单的悬停、焦点、颜色与按下反馈继续使用 CSS 过渡。
- CSS 过渡统一引用 `--motion-*` 变量。禁止在单个组件里重新写一套与令牌冲突的时长或缓动。

核心文件：

| 文件 | 职责 |
| --- | --- |
| `web/src/motion.ts` | JavaScript 过渡、变体、方向与减少动态效果判断 |
| `web/src/touchGestures.ts` | 手势轴锁定、速度采样、提交判定、边界阻尼与滑动互斥 |
| `web/src/styles-motion.css` | CSS 动效令牌、共享滑块、融化面板与全局交互节奏 |
| `web/src/components/MotionTabSlider.vue` | 跨按钮共享 `layoutId` 的选中滑块 |
| `web/src/App.vue` | 全局 `MotionConfig` 与 `LazyMotion` |

## 动效令牌

### 时长

| 令牌 | 数值 | 用途 |
| --- | --- | --- |
| `--motion-duration-instant` | 100 ms | 按下、图标微反馈 |
| `--motion-duration-fast` | 160 ms | 悬停、颜色、边框、阴影、轻量进出 |
| `--motion-duration-base` | 240 ms | 常规面板、旋转箭头、卡片切换 |
| `--motion-duration-slow` | 420 ms | 抽屉、大范围展开、视图移动 |

### 缓动

| 令牌 | 曲线 | 用途 |
| --- | --- | --- |
| `--motion-ease-out` | `cubic-bezier(0.16, 1, 0.3, 1)` | 默认进入与落位，快起慢停 |
| `--motion-ease-in` | `cubic-bezier(0.4, 0, 1, 1)` | 快速离场与释放 |
| `--motion-ease-in-out` | `cubic-bezier(0.65, 0, 0.35, 1)` | 高度折叠、尺寸变化 |

### 弹簧

| 场景 | stiffness | damping | mass | 说明 |
| --- | --- | --- | --- | --- |
| 选项卡滑块 | 520 | 42 | 0.72 | 响应快、落位稳，不产生明显回弹 |
| 内容面板切换 | 430 | 38 | 0.78 | 位移与方向切换保持柔和连续 |
| 设置面板展开 | 390 | 40 | 0.82 | 位移和纵向缩放更克制，避免大字晃动 |
| 手势回位 | 520 | 44 | 0.90 | 拖拽释放后快速接手并稳定落位 |
| 手势关闭 | 460 | 42 | 0.95 | 从当前速度继续离场，不额外弹跳 |

## 全局交互反馈

- 按钮、图标按钮、写信按钮与导航行的悬停颜色和阴影使用 160 ms 快时长；按下缩放使用 100 ms。
- 按下缩放上限为桌面控件约 `0.975`，大卡片不超过 `0.99`。不要对文字密集的大面板整体做明显缩放。
- 焦点环、颜色、边框和阴影可以使用 CSS 过渡；焦点不应等待动画结束才出现。
- 无限动画只保留加载、同步、骨架屏与引导标记等具有状态语义的场景。减少动态效果时必须停止或压缩到近零时长。

## 共享选项滑块

所有互斥选择组的选中态都不使用普通背景颜色的瞬切，而是由 `MotionTabSlider` 在按钮之间共享布局。适用范围包括导航选项卡、分段切换器、单选卡片、二维卡片网格和颜色预设环；单按钮开关、多选清单和独立步进器不属于此模式。

```vue
<MotionTabSlider
  :active="mode === option.id"
  layout-id="calendar-mode-slider"
  border-radius="8px"
  variant="raised"
/>
```

### 视觉变体

| `variant` | 默认外观 | 典型场景 |
| --- | --- | --- |
| `sidebar` | 蓝色浅底，并按位置叠加 3 px 强调线 | 主导航、文件夹与设置页章节 |
| `raised` | 表面色底板与柔和投影 | PIN 超时、AI 推理强度、分段切换器、登录/注册 |
| `soft` | 浅色强调底与 2 px 细环 | 主题、语言、删除模式、服务商与邮件删除范围 |
| `tone` | 读取选项的 `--choice-color` / `--choice-soft` | 权限档位、备份方式等语义色选择 |
| `ring` | 透明底板与外扩色环 | 强调色色块 |

同一组内使用同一个变体。按钮的底色由滑块承担，但文字、图标、边框、禁用态和勾选标记继续表达当前状态。旧选中态的静态 `background` 与 `box-shadow` 由 `.motion-choice` 统一清除，避免与滑块叠加；任何自定义品牌色都应通过 `--choice-color` 与 `--choice-soft` 提供。

选项组与每个直接按钮需要以下结构：

```vue
<div class="segmented-control motion-choice" role="group">
  <button
    v-for="option in options"
    :key="option.id"
    :class="{ active: selected === option.id }"
  >
    {{ option.label }}
    <MotionTabSlider
      :active="selected === option.id"
      layout-id="unique-group-slider"
      border-radius="8px"
      variant="raised"
    />
  </button>
</div>
```

使用规则：

1. 每一组独立选项必须使用唯一 `layout-id`。相同状态在两个位置显示时仍要分开，例如任务统计卡使用 `tasks-stat-filter-slider`，下方筛选器使用 `tasks-filter-slider`。
2. 同一页面中的不同组不得复用同一个 `layout-id`，避免滑块跨组飞行。
3. 滑块尺寸由父按钮决定；一维选项卡和二维网格都只交给布局投影，不要计算像素坐标或写入响应式延迟。网格在桌面为多列、移动端为单列时，同一滑块可自然改变方向与尺寸。
4. 必须把 `borderRadius` 作为内联样式传给 `layout` 元素，避免缩放过程中圆角失真。若布局元素带阴影，也应把 `boxShadow` 放在内联样式中。
5. 可滚动祖先使用 `layoutScroll`，固定定位祖先使用 `layoutRoot`。设置页、模块页面、登录页和弹层滚动区都遵循这一规则。
6. 选项按钮必须设置 `position: relative` 并建立隔离层叠上下文，避免绝对定位滑块逃逸到面板或弹层；滑块以高于普通 `span` 子项选择器的优先级固定铺满按钮，放在按钮底色之上、内容之下，并设置 `pointer-events: none`。它不能遮挡点击、文字、边框或焦点环。
7. 侧栏滑块带一条随选中态移动的 3 px 强调线。移动端设置页隐藏侧栏式竖线，展开时滑块底部圆角归零，与内容面板连成一个整体。
8. 减少动态效果时滑块直接落位，但仍保留颜色、边框、勾选与焦点反馈，不能只靠滑动表达选中。
9. 多选组不能共享一个滑块；每一项只显示独立的选中符号。颜色选择器、命令菜单和普通下拉列表不强行套用分段滑块。

当前互斥组覆盖：

- 侧栏：`sidebar-mode-slider`、`sidebar-folder-slider`。
- 设置页：`settings-delete-mode-slider`、`settings-ai-reasoning-slider`、`settings-pin-timeout-slider`、`settings-theme-slider`、`settings-language-slider`、`settings-accent-slider`、`settings-section-slider`。
- 邮件、模块与认证：`mail-view-filter-slider`、`calendar-mode-slider`、`tasks-stat-filter-slider`、`tasks-filter-slider`、`auth-mode-slider`。
- 弹层：`account-provider-slider`、`grant-tier-slider`、`grant-backup-slider`、`mail-delete-scope-slider`。

## 设置页折叠与展开

### 窄屏选项卡面板

`840 px` 以下，设置导航和当前内容组成手风琴式排列。内容容器保持挂载，通过 Motion 动画切换状态。

收起目标：

```text
height: 0
opacity: 0
y: -10 px
scaleY: 0.985
filter: blur(7px)
pointer-events: none
inert: true
```

展开目标：

```text
height: auto
opacity: 1
y: 0
scaleY: 1
filter: blur(0px)
pointer-events: auto
inert: false
```

时间关系：

1. 高度使用 420 ms 的自定义 ease-out，从 `0` 到 `auto`。
2. 透明度延迟 70 ms 开始，避免内容在仍被高度裁切时提前出现。
3. 模糊延迟 40 ms 回落，与透明度和高度重叠，形成“融化后落位”的连续感。
4. 收起时透明度与模糊先走，高度在 50 ms 后开始收拢，避免正文被生硬截断。
5. 面板 transform-origin 固定在顶部中心。只对单个设置面板使用纵向缩放，不对整页做缩放。

切换行为：

- 桌面端直接在右侧替换内容。
- 窄屏且当前面板已展开时，先收起旧面板；约 340 ms 后切换选中项并在新选项卡下方展开。切换发生在面板不可见时，不允许内容先跳到新位置再淡出。
- 窄屏且当前面板已收起时，可以直接切换并展开新面板。
- 连续快速点击时取消旧的待切换任务，以最后一次点击为准。
- 面板收起后必须同时设置 `inert` 与 `aria-hidden`，确保键盘不会进入高度为零的内容。

### 面板内容切换

同一设置页内部的章节切换使用 `AnimatePresence` 的 `popLayout` 模式，并放入单个按章节键控的运动容器。

- 进入：透明度 `0 → 1`，纵向 `12 → 0 px`，模糊 `7 → 0 px`，横向从方向侧 `18 px` 进入。
- 退出：透明度 `1 → 0`，纵向 `0 → -8 px`，模糊 `0 → 5 px`，横向向反方向离开 `12 px`。
- LTR 下向后切换从右侧进入，向前切换从左侧进入；RTL 自动反向。
- 方向通过动态变体的 `custom` 参数传入，不把方向编码成响应式延迟状态。
- 内容容器使用 `layout` 平滑高度变化；禁止再把会改变几何的 CSS 放到 `animate` 目标中与布局测量竞争。

### 页内语言折叠

语言选择器使用独立 `AnimatePresence` 直接包裹条件子节点，不能把 `v-if` 放在 `AnimatePresence` 自身上。

- 从 `height: 0`、`opacity: 0`、`y: -8 px`、`blur(6px)` 进入 `height: auto`。
- 退出收敛到 `height: 0`、`opacity: 0`、`y: -6 px`、`blur(5px)`。
- 外容器负责裁切和高度，内层 `.settings-disclosure__content` 保留内边距；不要让高度为零的元素仍携带可见 padding。
- 箭头使用 240 ms 旋转，与内容展开同步但不抢内容节奏。

## 弹层、抽屉与手势

- 拖动阶段由 `MotionValue` 或直接 `transform` 写入驱动，每个指针移动都不触发 Vue 响应式渲染；元素在边界内严格按指针 1:1 移动，越界后使用渐近阻尼而不是硬停。
- `GestureVelocityTracker` 只读取最近一次移动；手指停稳超过 50 ms 后释放速度归零。提交判定同时接受距离和同向快扫，反向快扫优先取消，避免已经达到距离阈值但正在折返时误触。
- 主轴锁定后立即停止旧动画并从 `MotionValue.get()` 读取当前位置；正在回位或离场的元素可以被重新抓住。回位与关闭弹簧使用释放速度作为初速度，不再用固定时长假装物理运动。
- 遮罩透明度必须和所在抽屉或弹层使用同一个位移源派生，拖动、折返和接管期间保持严格同步。不要把位移写入父级 CSS 变量，避免整棵子树反复样式计算。
- 空间方向必须一致：写信抽屉从哪一侧进入就向哪一侧关闭；移动导航和阅读器沿逻辑边缘方向返回；窄屏模态框变为底部面板并向下关闭；邮件行在原位左右露出操作并在同轴释放。
- `touch-action` 按拖拽主轴声明：横向手势容器使用 `pan-y`，纵向面板拖柄使用 `none`。纵向滚动区域在确认主轴前不得阻止页面滚动；手势取消事件必须直接回位，不能按成功释放提交。
- 所有命令式 `animate()` 调用前都通过 `shouldReduceMotion()` 检查应用设置与系统偏好。减少动态效果时保留直接跟手，但压缩释放惯性、回弹和装饰性运动；焦点、状态文字和遮罩变化仍然清晰可见。
- 拖动可操作区域保持至少 44×44 px 的实际触达范围。按钮上的手势在未锁定主轴时不能吞掉点击，也不能仅因按下就冻结正在进行的入场或回位动画。

当前覆盖：

- 邮件会话行：左右跟手、单向展开互斥、反向快扫取消、弹性越界和速度回位。
- 收件箱下拉同步：仅在列表顶部且主轴向下时接管，支持距离或下拉快扫提交，中途可再次抓住未收起的指示器。
- 写信抽屉：从逻辑方向外侧进入，标题栏横向拖动同步淡化遮罩，可从关闭动画中拉回。
- 移动导航：按 LTR/RTL 从逻辑边缘进入和退出，横向拖动关闭时遮罩与侧栏共用一个位移进度。
- 移动阅读器：覆盖邮件列表时从进入方向反向轻扫返回，未过阈值按速度弹回，返回按钮复用同一离场动画。
- 窄屏模态框：贴底显示，标题栏向下拖动关闭，向上拖动带弹性边界；桌面端仍保持居中缩放落位。

## 视图与列表过渡

- 一级视图切换使用 160–240 ms 的淡入与 7 px 内位移，退出方向与进入方向保持一致。
- Toast 与轻提示从底部进入，使用 160 ms 透明度与 240 ms transform；离开时不做夸张缩小。
- 列表内新增或删除的附件、错误与进度项只做小范围位移和透明度变化，避免多个元素同时大幅弹簧造成视觉噪声。
- 列表错峰使用 Motion 变体的 `delayChildren` / `staggerChildren` 或动态 `custom`，不要把索引乘数写进响应式秒数并触发整组重算。

## 减少动态效果

减少动态效果有两个入口，必须同时生效：

1. 操作系统 `prefers-reduced-motion: reduce`。
2. 应用“外观 → 动效与可读性”中的减少动态效果开关。

实现要求：

- `MotionConfig` 在应用开关开启时使用 `reducedMotion="always"`，否则使用 `reducedMotion="user"`。
- CSS 变量在系统媒体查询或 `:root[data-motion="reduced"]` 下全部降到 `0.01ms`。
- 旧的无条件 `transition-duration: 0.01ms !important` 兜底规则继续保留，覆盖尚未迁移的简单样式。
- 命令式动画调用 `shouldReduceMotion()`，不要只检查媒体查询而漏掉应用开关。
- 减少动态效果时仍应保留清晰的瞬时状态变化和焦点反馈；不得仅用动画表达成功、失败或选中。

## 性能约束

- 常规动画优先只改变 `transform` 与 `opacity`。模糊和高度只用于明确的面板展开/切换，并限制在单个局部容器内。
- 不长期对所有元素声明 `will-change`。常驻的共享滑块可保留 transform 提示，其余进入、退出与高度动画交给 Motion 在动画期间管理。
- `layout` 动画中，位置、尺寸、圆角、阴影等会变化的 CSS 放在 `style`；动画目标只放视觉属性。
- 模糊半径控制在 5–7 px。不要对整页、长列表或固定背景做动态 blur。
- 收起面板使用 `overflow: hidden` 裁切，展开后由外层滚动容器负责滚动，避免嵌套滚动条。
- 不要用 `setInterval` 或反复 `setTimeout` 模拟弹簧；需要弹性时使用 Motion spring，并把拖动速度作为 `velocity` 传入。

## 验收清单

每个新增或修改动效的合并请求至少完成以下检查：

- 1280 px 桌面：侧栏主应用与文件夹滑块落点分别准确覆盖选中行；设置页九组以上章节切换时，内容不横向溢出、滑块不跨组。
- 约 390–450 px 窄屏：设置页初始只显示折叠导航；展开后内容紧贴触发选项卡；再次点击可完全收起；切换另一项时先收起再展开。
- 约 390–450 px 窄屏逐项拖拽会话行、下拉同步、写信抽屉、移动导航、阅读器和底部弹层：跟手无滞后、反向快扫可取消、半途可重新抓住、RTL 方向正确。
- 连续快速点击两个不同设置项，最终只展开最后点击项，无重复面板、无残留 `inert`。
- 收起后 Tab 键不能进入隐藏面板；展开后第一个可交互控件可正常获得焦点，焦点环不被滑块遮挡。
- RTL 下设置章节方向切换与侧栏位置镜像正确，滑块圆角和强调线方向不反转错误。
- 打开应用内减少动态效果后，滑块、面板、弹窗和抽屉在视觉上立即落位；系统减少动态效果时同样生效。
- 设置页、日历、任务、账户、授权和删除弹层中的互斥选项切换时，滑块沿一维或二维布局连续移动；没有旧底色与新底色双重叠画。
- 键盘聚焦任一选中按钮时焦点环仍完整可见；禁用项不能触发滑块移动。
- 浏览器控制台无 Motion `strict` 警告、无重复 `layoutId` 警告、无 Vue 运行时错误。
- 运行：

```sh
npm --prefix web run check
npm --prefix web run build
```

## 新增动效决策表

| 需求 | 首选方案 |
| --- | --- |
| 按钮悬停、焦点、颜色变化 | CSS transition + `--motion-duration-fast` |
| 同组互斥选项选中态移动 | `MotionTabSlider` + 唯一 `layoutId` |
| 条件内容的进入与退出 | `AnimatePresence` 直接包裹条件子节点 + `m` |
| 单面板高度展开 | `height: 0 ↔ auto` + opacity + 小位移 |
| 章节前后切换 | 动态变体 + `popLayout` |
| 拖动跟手与回弹 | Motion `animate()` spring + `velocity` |
| 大型背景或滚动叙事 | 仅在有明确产品需求时使用，并先评估性能与减少动态效果 |

只要方案会引入新的时长、弹簧、缓存层或布局投影，就应先把新增令牌写进 `motion.ts` / `styles-motion.css` 并更新本文，而不是在组件内创建孤立数值。
