# Alma Herdr for Lithe

基于 **Alma 的 Herdr** 改装、使用 [Viva](https://github.com/vivaui/viva) 实现的 [Lithe IDE](https://github.com/1lck/Lithe-IDEA) 多 Agent 对话插件（插件 ID：`io.github.xiaoyumuxi.alma-herdr`），也可作为独立桌面程序运行。

在一个窗口里与 **Claude Code**、**Codex**、**Antigravity（agy）**、**pi**、**omp**、**OpenCode** 对话。与 Alma 的 Herdr 同样采用**界面和终端各管一半**的方式：

- **Chat**：读取各家 CLI 写在本机的会话日志，渲染为消息、工具步骤与 diff。
- **Terminal**：每个会话背后是真实终端里运行的原版 CLI；审批弹窗与工作状态从屏幕实时识别，你的消息和按键直接输入终端。

不直接调用模型 API，也不读取密钥；登录、模型、MCP、hooks 全部沿用你本机已有的 CLI 配置。可选的 AI 翻译通过 Lithe 已配置的 AI 供应商（`ai.generate` 权限）生成译文。插件在独立进程中自绘界面（`processView`），不依赖 Lithe 宿主内建 AI 或 `agent-manager`。

> 本插件为实验性社区插件，按需安装、可随时卸载。

## 支持平台与要求

- **Lithe IDE**：支持 `processView` 协议 v1（Lithe Desktop `0.9.0` 及以上）
- **预构建平台**：
  - macOS Apple Silicon（`darwin-arm64`）
  - macOS Intel（`darwin-x64`）
  - Windows x64（`windows-x64`）
  - Linux x64（`linux-x64`）
  - Linux ARM64（`linux-arm64`）
- **OpenCode** 以 2.6.7 为准，支持 PATH 或 `~/.opencode/bin` 安装。会话列表只读访问 `$XDG_DATA_HOME/opencode/opencode.db`（默认 `~/.local/share/opencode/opencode.db`），兼容 v1、v2 历史。默认遵循 CLI 权限配置，自动同意使用 `--auto`。模型切换、首次信任和交互审批在 Terminal 中操作。每轮统计按请求累加，输入包含缓存读写，输出取 CLI 的 `tokens.output`。
- **使用对话**需在本机安装并登录对应的 Agent CLI（`claude`、`codex`、`agy`、`pi`、`omp` 或 `opencode`）

## 安装

### 方式一：通过 Lithe 插件市场

本仓库已添加 `lithe-idea` 主题标签；被 Lithe Store 未审核列表收录后，可直接在 Lithe 的 **「设置 → 插件 → 插件市场」** 中搜索 **Alma Herdr** 安装。

### 方式二：从 GitHub Releases 手动安装

1. 前往 [Releases](https://github.com/xiaoyumuxi/lithe-plugin-alma-herdr/releases) 下载对应平台的 `.zip` 安装包。
2. 在 Lithe 中打开 **「设置 → 插件」**，点击右上角 **「从文件安装…」**，选择下载的 ZIP 包并确认。
3. 不再需要时可在 **「设置 → 插件 → 已安装」** 中卸载。

## 在 Lithe 中使用

- 打开受信任的本地项目，点击左侧 **「Alma」** 展开对话列表。
- 选中已有会话或新建会话后，对话在编辑器标签中打开；点击标题栏移动按钮可在编辑器标签与右侧 **「Alma Chat」** 之间切换，同一会话始终只有一份实例。
- 同一项目复用会话、输入草稿和终端；配色、字体与界面语言跟随 Lithe。关闭项目会释放界面，已由 `herdr-core` 托管的终端进程会继续运行，直到归档、移除对话或闲置休眠。
- 会话列表汇总本机所有目录的会话，打开时默认停在当前项目；点击列表标题栏的筛选按钮可切换工作区、改为按工作区分组，或把工作区标签放回列表上方。每个项目只接回自己启动的终端；未受信任项目会先询问，暂不支持远程项目。
- 对话进行中、消息排队中、等待额度恢复或等待闲置休眠时，即使收起窗口，插件进程也会保持运行；空闲后由 Lithe 按通用策略回收。

## 独立运行

本地构建或独立运行需要 **Go 1.27.4+**。单独使用系统终端无需安装 Agent CLI。

```sh
go run ./cmd/alma-herdr            # 浏览并操作本机所有会话
go run ./cmd/alma-herdr -demo      # 演示模式（仅使用示例会话，不读写本机数据）
```

| 参数 | 作用 |
| --- | --- |
| `-cwd <目录>` | 只列这个目录的会话 |
| `-theme light\|dark\|soft-dark` | 初始主题 |
| `-lang en\|zh` | 界面语言，默认跟随系统 |
| `-width` / `-height` | 初始窗口大小 |

## 主要功能

- **发送与续接**：回车发送，Shift+回车换行；支持直接粘贴文件或截图（以路径附加到消息末尾）。给旧会话发消息会自动续接（`claude --resume`、`codex resume` 等）。
- **消息里的技能与链接**：消息开头的技能显示为标签，网址和绝对路径可直接点开；CLI 给出的下一句建议显示为输入框占位文字，按 Tab 填入。
- **消息排队与审批弹窗**：CLI 启动中或有权限弹窗时消息先以灰色排队显示，不会误打入弹窗；弹窗渲染为可点击卡片，也支持方向键加回车。
- **列表分组与暂缓**：按「等你处理、进行中、今天、昨天、过去 7 天、更早」分组；右键可将对话「暂缓」到指定时间再回到列表，期间提出新问题会提前回来；处理完的对话可标记为「完成」，收进底部折叠的分区，有新动静时自动回到列表；归档会话留在底部「以往的对话」中只读查看（移除不删除 CLI 原始日志）。
- **模型、权限与补全**：对话内直接切换模型与推理强度，点击列表行或输入框的盾牌可切换空闲会话的权限档；输入 `/`、`@`、`$` 弹出补全，见下表。
- **AI 翻译**：对话标题栏的语言按钮或列表“更多”菜单可切换关闭、双语（原文和译文）和译文（替换原文）。开启后把 Agent 的思考过程和回复按 Markdown 块翻译成当前界面语言，代码块、命令、路径和已是目标语言的文本不会发送；使用 Lithe 里配置的 AI 供应商，默认关闭。
- **图片、命令输出与轮次导航**：进行中的步骤只显示最近 4 步，结束后收成一行；折叠步骤内直接展示工具返回图片与回复中的本机图片（支持放大、滚轮缩放、`←`/`→` 切换、Esc 关闭）；展开命令显示完整命令与语法高亮输出；超过 5 条消息时右侧显示轮次导航条。
- **额度监控与自动续聊**：列表底部展示各账户剩余额度（低于 10% 标红，支持展开查看全部账户与重置时间、图钉固定）；触发限流时自动移入「已暂缓」倒计时并在恢复后自动发送 `Continue`（可在更多菜单中关闭）。
- **闲置自动休眠**：CLI 闲置 30 分钟后结束它的进程，释放内存和终端；对话仍在列表里，照常查看，再发消息就按原来的模型和权限续接。归档或移除对话则在 CLI 空闲后立即结束。以下情况不休眠：正在工作、等你回答、额度用完等待恢复、有未达成的目标或定时循环、还有它启动的后台程序（如开发服务器）、终端里有 24 小时内输入未发送的文字。时长可在列表“更多”菜单 →「空闲智能体自动休眠」里改为 15 分钟到 4 小时或关闭。
- **普通终端**：点击「新对话」→「终端」在所选工作区打开系统默认 Shell。移除终端会结束其进程。普通终端与 Agent 的终端视图都支持直接输入、中文输入法、粘贴、Tab、方向键和 Ctrl+C。
- **终端回滚**：Terminal 视图支持滚轮、触控板、滚动条与 Page Up / Page Down 回翻（最多保留 2000 行历史），打字自动回到底部。
- **旧的 Codex 会话**：Codex 会把约 12 天未写入的日志压缩为 `.jsonl.zst`，插件照常列出；打开时解压到本用户缓存目录的副本（最多留 6 份、24 小时），不改动原文件。
- **并发保护**：已在其他终端运行的会话只读展示，防止双进程同时写入同一份日志。

### 输入框里的 `/`、`@`、`$`

三个符号在六家 Agent 里都可用，选中后写入的是该 CLI 自己认的写法：

| Agent | `/` 命令 | `@` 列出 | `@` 选中文件 | `@` / `$` 选中技能 | 子 Agent |
| --- | --- | --- | --- | --- | --- |
| Claude Code | 命令、技能 | 文件、子 Agent | `@a.go`、`@"a b.go"` | `/name`（置于开头） | `@agent-name` |
| Codex | 命令 | 文件、技能 | `a.go`、`"a b.go"` | `$name` | — |
| Antigravity | 命令、技能 | 文件 | `@a.go`、`@a b.go` | `/name`（置于开头） | — |
| pi | 命令、技能 | 文件 | `@a.go`、`@"a b.go"` | `/skill:name`（置于开头） | — |
| omp | 命令、技能 | 文件 | `@a.go`、`@"a b.go"` | `/skill:name` | — |
| OpenCode | 命令 | 文件、子 Agent、技能 | `@a.go`、`@a b.go` | `@name` | `@name` |

- `$` 在每家都列出技能。只在开头生效的写法会移到消息最前，原有文字作为参数跟在后面。
- 光标在消息中间也能补全；中文后面可直接输入，不必先打空格；`＠`、`＄`、`￥`、`、`、`／` 等同于半角符号。
- OpenCode 只认从它自己列表里选中的文件与技能，插件发送时会在终端里代为选择；列表里没有的名字按普通文字发送。
- pi 不展开消息里的 `@文件`，由模型按路径自行读取。

## 已知限制

- 默认优先连接 `herdr-core`（查找路径与 Alma 一致）：关闭窗口只断开连接，任务继续运行，再次打开按项目目录接回。没有窗口接管、闲置超过 1 小时的终端，由当时打开着的其他项目窗口按同样规则休眠；Lithe 完全退出期间不处理，等下次打开。未安装 `herdr-core` 或使用 `-local` 时回退到本地 PTY / Windows ConPTY，关窗会中断任务。
- 额度恢复后的自动续聊需在界面保持打开时发出；关闭期间错过的，12 小时内重开会补发。
- 剩余额度默认仅读本机已有记录（Codex 日志、Claude Code 的 `.claude.json`、运行中的 Magpie），展开面板时才按需查询 Claude Code 与 Antigravity（1 分钟内不重复）；不读取或保存登录令牌，不消耗对话额度；Codex 使用 API Key 登录时不显示额度。
- 审批弹窗与就绪状态依赖屏幕文本识别；若上游 CLI 界面大改导致未识别，可直接切到 Terminal 操作，并将新屏幕样本补入 `prompt/*_test.go`。
- `agy` 仅列出 `history.jsonl` 中有记录的会话，且无 Ask 权限档；`pi` 无权限档。
- Windows 上 Codex 会逐字读取粘贴内容，数千字长消息可能需要等待数秒发送。

## 目录结构

| 包 | 内容 |
| --- | --- |
| `core` | 共享类型与 `Backend` 接口 |
| `transcript` | 六种 CLI 会话记录的发现、解析与增量读取 |
| `limit` | 限流提示识别与恢复时间计算 |
| `pty` | CLI 启动参数、PTY/ConPTY、VT 屏幕与滚动历史、按键编码 |
| `hc` | `herdr-core` 客户端：启动、接回与断开托管终端 |
| `proc` | 跨平台进程状态与文件占用检查 |
| `prompt` | 屏幕弹窗、状态行与输入就绪识别 |
| `runtime` | 组合实现 `Backend`：新建、恢复、排队发送与自动续聊 |
| `quota` | 各 CLI 本机记录与 Magpie 额度读取 |
| `catalog` | 各 CLI 的模型、推理强度、命令、技能与子代理目录 |
| `repo` | 通过 `git` 和 `gh` 读取分支与 PR 状态 |
| `i18n` | 中英文词条（沿用 Alma 键名，自有词条以 `lithe.` 开头） |
| `ui`、`theme` | Viva 界面与主题配色 |
| `plugin` | Lithe 插件接入层：工作区隔离、窗口、外观、信任与保活 |
| `cmd/lithe-alma-herdr`、`cmd/alma-herdr` | Lithe 插件后端入口与独立桌面程序入口 |

## 构建与测试

```sh
make check     # 格式检查、go vet、测试并打包到 dist/（与 CI 一致）
make package   # 仅构建并打包到 dist/
```

`runtime/fakecli_test.go` 在真实终端里模拟 Claude 与 Codex 完成「新建、信任弹窗、对话、关闭、重开、续聊」，无需登录或消耗 token；`plugin/lithe_test.go` 模拟 Lithe 宿主启动插件进程测试窗口、主题与信任流程。

以下集成测试默认跳过，按需通过环境变量开启：

| 环境变量 | 说明 |
| --- | --- |
| `ALMA_HERDR_TEST_HC=1` | 使用本机安装的 `herdr-core`（独立会话名和目录；Windows 需在桌面会话下运行） |
| `ALMA_HERDR_TEST_CLI=1` | 使用本机安装的 `claude` / `codex` 对话（独立配置目录与本地模拟模型服务，无需登录） |

## 致谢与许可

- 本仓库代码遵循 [Apache-2.0 License](LICENSE)。
- 界面、交互、弹窗识别规则、`catalog` 与 `assets/icon.png`、`assets/icon.svg`（由原图描摹）移植自 [Alma](https://github.com/yetone/alma) 的 Herdr（界面对照 0.4.3222，MIT License，Copyright (c) 2025-2026 yetone，全文见 [catalog/LICENSE.alma](catalog/LICENSE.alma)）。
- 其余厂商图标来自 LobeHub Icons（MIT License），线条图标来自 Lucide（ISC License）。
