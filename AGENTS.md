# Cith / SunbatwoBot 开发指南

本指南适用于整个仓库。改桌面端时同时阅读 [packages/desktop/AGENTS.md](packages/desktop/AGENTS.md)。下文以仓库根目录为命令工作目录，Core 模块路径相对 `packages/core/`。

Cith 是自托管的个人 Agent。Core 负责接入 QQ（OneBot v11 反向 WebSocket）、微信和桌面客户端，运行多轮工具调用、记忆与定时任务。Web 面板通过独立的管理 API 连接 Core。桌面端既能连接远端 Core，也能启动随安装包分发的本地 Core。

## 从任务找到入口

| 要改什么 | 先看哪里 | 重点验证 |
|---|---|---|
| 消息接收、附件、回复 | `bot/servers/`、`bot/adapters/`、`types/segment.ts` | 消息段转换、投递回执、不同通道的能力差异 |
| 白名单、命令、主动聊天 | `pipeline/context.ts`、`pipeline/index.js`、`pipeline/handlers/` | 管理员身份、目标会话、处理器顺序 |
| 模型请求、工具循环、中断 | `agent/Agent.ts`、`agent/client.ts`、`agent/tools.js` | 调用配对、缓存前缀、审批与中断 |
| 会话、记忆、笔记 | `agent/AgentManager.ts`、`agent/session-store.ts`、`agent/recorder.js`、`agent/notes.ts` | 会话隔离、保存失败、重启恢复 |
| 配置、提示词、管理接口 | `config.js`、`services/prompt-store.ts`、`api/actions/` | 默认值、用户数据保留、接口可读写范围 |
| Web 面板 | `packages/web/server/index.mjs`、`packages/web/src/` | BFF 转发、事件流、Web 构建 |
| 桌面客户端、安装与更新 | `packages/desktop/src/`、`scripts/stage-desktop-core.js` | 本地与远端模式、打包资源、桌面版本号 |
| 共享 UI | `packages/ui/` | Web 和桌面两个消费端的构建 |

## 环境与命令

使用 **Node.js 24 或更高版本** 和 npm workspaces。根目录维护统一的 `package-lock.json`。依赖加到实际使用它的 workspace，例如 `npm install <包名> -w packages/core`。Core 运行依赖必须在其清单中声明，桌面打包会按生产依赖关系装配。Electron 依赖固定到精确版本。

| 命令 | 用途 |
|---|---|
| `npm ci` | 按根 lockfile 安装所有 workspace 依赖 |
| `npm run setup -- --check` | 只读检查环境、配置、端口及 Web 对接 |
| `npm run setup -- --no-start` | 交互配置 Core 和 Web，完成后不启动。去掉 `--no-start` 可继续启动，`--force` 会备份并重新生成已有配置 |
| `npm start` | 运行源码入口 `packages/core/index.js`，Node 直接擦除 TS 类型 |
| `npm run build` / `npm run start:dist` | 编译并复制资源到根 `dist/`，再运行 `dist/index.js` |
| `npm run build:watch` | 监听 Core 代码转译，资源变更需另跑完整构建 |
| `npm run server -w packages/web` / `npm run dev -w packages/web` | 分两个终端启动 Express BFF 和 Vite 前端 |
| `npm run dev -w packages/desktop` | 启动 Electron 开发环境。使用内置 Core 前先构建根 `dist/` |
| `npm run build:web` / `npm run build:desktop` | 分别执行子包的类型检查与构建，输出到 `packages/web/dist/` 和 `packages/desktop/out/` |
| `npm run build:all` | 构建 Core 和 Web，桌面端需单独构建 |
| `npm run bundle:desktop` | 构建 Core、装配内置资源并运行 electron-builder |
| `npm run add-stickers` | 调用视觉模型批量生成表情包描述和标签，写入清单 |
| `bash update.sh` | 快进拉取、按需安装和构建。支持 `--web`、`--no-web`、`--stash`、`--force` 等，不负责重启服务 |

**构建会覆盖配置。** `tsconfig.build.json` 使用 `noCheck`，随后 `scripts/copy-assets.js` 复制技能、工作区、表情包及 `prompts/system.md`。如果存在 `packages/core/config.json`，它会覆盖 `dist/config.json`。不要把本机 `dist/` 当成可直接公开分发的产物。

## 测试与验证

- `npm test` 运行 `tests/**/*.test.mjs` 下的单元、集成和 Core 系统测试。单文件示例为 `node --experimental-test-module-mocks --test tests/reply-tool.test.mjs`。新增测试沿用 Node 内置的 `node:test` 和 `node:assert/strict`。
- `node --test tests/core-system.test.mjs` 单独运行系统测试。它启动真实 Core 子进程，用桌面 WebSocket 发送消息，检查本地模拟 LLM 收到的用户输入和 `manage_plan` 回执，再验证客户端回复、面板鉴权与 `shutdown`、重启后 `#plan` 恢复及跨会话隔离。
- 系统测试需要本机随机端口通信。它用临时 `CITH_CONFIG` 和 `CITH_DATA`，关闭 QQ、微信、长期记忆和默认搜索 MCP。新增场景沿用隔离方式，清理子进程、服务及临时文件。QQ 联调需接入支持 OneBot v11 反向 WebSocket 的协议实现，微信联调需登录。系统测试不覆盖 Electron 窗口或浏览器交互。
- 根目录没有独立的 lint 或 typecheck 脚本。运行 `node node_modules/typescript/lib/tsc.js -p tsconfig.json` 检查 Core 类型。Web 和桌面各自用 `tsc -b`，改共享 UI 时验证两端。
- 测试断言可观察行为，例如工具结果是否配对、会话是否串线。避免断言某个可调阈值最优。失败时先核对预期和实际行为，再判断是实现回归还是测试需要更新。

## 配置、数据与运行边界

### 先确认运行的是哪一份 Core

| 运行方式 | 默认配置文件 | 数据根 |
|---|---|---|
| 源码 | `packages/core/config.json` | `packages/core/` |
| 本地构建产物 | `dist/config.json` | `dist/` |
| 桌面内置 Core | `userData/core/config.json` | `userData/core/` |
| Docker Compose | 容器内 `/app/profile/config.json` | 宿主机 `./profile/` 挂载到 `/app/profile/` |

`CITH_CONFIG` 指向文件，`CITH_DATA` 指向目录，两者独立。数据根下有 `data/`、`prompts/`、`skills/`、`stickers/` 和 `workspace/`。微信登录目录另由 `wechatStorageDir` 和 `WechatBotServer.ts` 的 `resolveWechatStorageDir()` 解析。切换数据根时检查提示词和技能是否已就位。

- 默认值在 `config.js`。配置缺失时启动会创建文件，已有文件由 `ensureUserConfig()` 补齐缺失字段。解析失败会中止启动，不能用默认值覆盖损坏的文件。
- 用户配置的普通对象合并一层，标量和普通数组整体覆盖。顶层以 `$` 或 `_` 开头的键作注释处理。`owner` 归一化为字符串数组，`members` 从 ID 到昵称的对象转成 Map。
- `mcpServers` 按 `name` 合并，同名整项替换，重复用户项取第一项。空数组仍保留默认来源。禁用默认搜索写 `"mcpServers": [{"name":"websearch","disabled":true}]`。命令 `$NODE` 解析为当前 Node 可执行文件。
- 运行时给 `config` 的顶层键赋值会经 Proxy 读改写配置。修改嵌套对象或数组时需重新赋值顶层键。`members` 和 `mcpServers` 不自动持久化。需要重启的设置见 `RESTART_KEYS`。
- 不提交密钥、用户配置、Web 的 `.env`、微信凭证、个性提示词及备份、会话、媒体、记忆库和构建产物。检查实际暂存内容，部分运行数据可能未被 `.gitignore` 覆盖。

### 服务启动与连接

`index.js` 补全配置并自检，按开关异步准备长期记忆，加载会话快照、初始化扩展，再启动接入服务、面板 API 和调度器。`shutdown`、SIGINT、SIGTERM 共用清理流程，停止调度、等待会话写入、关闭记忆服务和扩展。

| 服务 | 默认连接方式 | 鉴权与开关 |
|---|---|---|
| QQ | OneBot v11 实现端反向连接 `ws://127.0.0.1:8080/onebot/v11/ws` | `enableOnebot`、`wsPort`、`token` |
| 微信 | SDK 登录后长轮询 | `enableWechat`、`wechatStorageDir` |
| 桌面消息 | `ws://127.0.0.1:2147` | `desktopPort`，与 OneBot 共用 `token` |
| 面板 API | `ws://127.0.0.1:2145/api/v1/ws`，仅监听回环地址 | 首帧 `auth`，使用独立的 `web.token` |
| Web BFF | 默认端口 2146，事件流 `/api/events` | `BOT_API_URL`、`BOT_API_TOKEN`，可选 `WEB_PASSWORD` 和 `WEB_SSL_ENABLED` |

OneBot 和桌面服务在接入令牌为占位值时跳过握手鉴权。部署前配置有效令牌，检查监听范围和白名单。QQ、微信和长期记忆默认开启，单独调试桌面时可在隔离配置中关闭。

## Core 开发约定

- 使用 ESM。相对导入写实际扩展名，包括 JS 导入 TS 时的 `.ts`。构建会改写相对扩展名。TS 只用可擦除语法，避免 enum 和构造参数属性。类型用 `import type`，JS 用 JSDoc 的 `import("./xxx.ts").Type`。
- 注释、日志、系统提示词用中文。Core 业务日志用 `utils/logger.js`，不写 `console`。技能脚本按约定把执行结果输出到 stdout。
- 跨模块上下文、会话空间和工具事件定义在 `types/index.ts`，消息段在 `types/segment.ts`。Agent 公用消息和工具类型在 `agent/types.ts`。模型协议、计划、审批、扩展等专用类型跟随实现模块，不重复定义。
- 新工具的参数类型跟随工具文件。模型生成的参数按不可信输入处理，字段先用 `unknown`，执行前校验和归一化。工具定义随每次请求发送，说明保持精简。

### 消息从哪里来，回复到哪里去

1. `BaseServer` 子类维护连接，`toSegments()` 归一化消息，`toEventMeta()` 提取身份和会话，`dispatch()` 组装 `CtxEvent`。图片、语音、附件等从消息段读取，本地媒体路径见 `media.localPath`。
2. `buildContext()` 用发送者 `userId` 判断 `owner`，用 `space.id` 匹配 `targetUserId` 或 `targetGroupId`。空数组代表全放行。未授权会话只允许管理员通过 `#bind` 引导绑定。
3. `pipeline/index.js` 依次执行 `user-commands`、`ai-chat`、`proactive-chat`，首个返回 `true` 的处理器结束分发。私聊和群内 @ 机器人进入直接对话。新增命令写入 `handlers/user-commands.js` 的 `cmds`，权限看 `needsAdmin`。新增独立行为按优先级插入处理器列表。
4. 具体 Adapter 用 `replyCapabilities()` 声明段类型，`sendReply()` 实现通道合并、节奏和投递回执，`sendMsg()` 发送单条消息。连接对象留在具体子类。新增通道要在连接和断开时注册、注销 Adapter，供 `services/adapter-registry.js` 路由主动消息。

图片按需通过 `recognize_image` 识别，校验格式、压缩逻辑见 `utils/image-type.js` 和 `utils/image-compress.ts`。收到 OneBot 语音时，Core 并行尝试获取音频和转写文本。转写依赖实现端的扩展能力，不支持时仍保留语音段。桌面媒体传输同时涉及 `utils/desktop-frame.ts` 和客户端 `src/main/backend.ts`，改协议时验证文本帧、二进制附件及图片编码。

### Agent 循环与模型协议

- `AgentManager.ts` 按 `from:id` 或 `from:id#conversationId` 管理实例。桌面端每条对话有独立的 `conversationId`，不改变用户身份。运行中收到的直接消息逐条写入记忆，`pendingMessage` 让下一步强制调用 `send_message`，连发只触发一次。正常收尾时仍有新消息则继续处理。`#stop` 和桌面 `abort` 帧可中断当前任务。
- 每次 `run()` 重扫技能并读取扩展来源目录。组装请求时保持稳定内容在前，顺序为内部提示词、个性提示词、技能列表、扩展目录、全局笔记、中期概要、历史消息、活跃计划和唤醒信息。临时指令加在尾部，避免破坏前缀缓存。
- `services/prompt-store.ts` 的 `readPromptMessages()` 供主对话和笔记维护共用，每次组装时重读。内部 `prompts/system.md` 随包分发，不暴露管理接口。Web 和桌面本地模式只编辑 `prompts/personality.md`，首次保存创建，更新时保留上一版 `.bak`。
- `bot/adapters/reply-tool.ts` 根据当前通道生成首个工具 `send_message`。每批先并行执行普通工具，再处理发言。每个已记录的 `assistant.tool_calls` 调用必须有对应 `role: "tool"` 和匹配的 `tool_call_id`。发送失败或部分失败也要将真实结果回传。
- `send_message` 可多次调用，空 `segments` 表示不发送。`finish_turn({})` 在本批回执记录后结束，可与最终发言同批。普通轮既无调用也无正文时静默结束，只有正文时纠偏一次，再次只返回正文才转成文本发送。
- `toolChainConvergeRounds` 控制汇报间隔，不限制总轮数。汇报轮保持工具表稳定，用 `tool_choice` 指定发言工具，失败时保留尾部说明重试。
- `toolTimeout` 以毫秒计。普通工具设为 0 时不限时。`run_shell` 分两层处理超时，命令自身按配置终止进程，外层等待预算额外加 10 秒。当前设为 0 时，命令自身不设定时器，外层仍会在 10 秒后停止等待。

### 工具、扩展与技能

| 任务 | 实现方式 |
|---|---|
| 新增常驻工具 | 在 `agent/tools/` 导出 `definition` 和 `execute`，在 `agent/tools.js` 的 `toolRegistry` 注册。普通工具统一经 `callTool()` 执行 |
| 跟踪执行状态 | `agent/tool-hooks.ts` 用 `executionId` 配对 `tool.start` 和 `tool.end`，经可选的 `sendToolEvent()` 投递。状态投递失败不能改变工具结果。`toolOutput` 控制额外的聊天播报 |
| 扩展工具来源 | 实现 `agent/extensions/registry.ts` 的 `ExtensionProvider` 并注册，参考 `mcp-provider.ts`。模型通过 `search_tools` 发现、`use_tool` 调用。具体扩展工具不进常驻工具表 |
| 新增技能 | 创建 `skills/<名称>/SKILL.md`，frontmatter 写 `name` 和 `description`。上下文只注入元数据和路径。脚本放在 `scripts/`，通过 `run_shell` 调用，可用 `process.argv[2]` 接收 JSON。社区技能安装参考 `skills/skill-manager/` |

### 审批门禁不可绕过

文件和脚本操作统一走 `run_shell`。默认工作目录是数据根下的 `workspace/`。`utils/file-security.js` 的 `resolveSrcPath()` 校验解析后的路径是否位于数据根内。工作目录校验本身不能限制命令的全部文件访问。

- 门禁集中在 `callTool()`。除已确认调用外，仅管理员在 `shellGate: "open"` 下直通。非管理员在所有模式下都要审查，管理员默认也要审查。
- `agent/shell-guard.ts` 只在返回 `allow` 时放行。`deny`、`unsure`、未配置 `guardModel` 或审查失败都需管理员确认。挂起项由 `agent/tool-approval.ts` 管理，10 分钟过期，队列已满时直接拒绝。
- 遇到 `ToolHold` 时停止本轮，不回填该批工具结果。Agent 通过 Adapter 发送 `tool_approval` 段，审批信息不进入模型上下文。并行批次中其他工具可能已经执行，不能假设整批已回滚。
- 管理员用 `#do-pending` 查看，用 `#do-yes <id...>` 或 `#do-no <id...>` 处理。`agent/approval-runner.ts` 把执行结果或拒绝记录写回原会话。不要从普通调用路径设置已确认标记。

## 记忆、持久化与定时任务

| 状态 | 行为与维护入口 |
|---|---|
| 当前上下文 | `agent/recorder.js` 按估算 token 控制体积。每次请求前按 `contextBudgetTokens` 折叠较旧的大段工具参数和结果，保留调用与回执配对 |
| 短期消息和中期概要 | 轮次结束后后台维护笔记，再检查 `chatSummaryThresholdTokens`。摘要保留近期消息和滚动事实，`#sm` 查看概要。清空时要防止旧摘要异步写回 |
| 全局笔记 | `agent/notes.ts` 使用独立维护工具，`services/notes-store.ts` 写入 `data/notes.json`。`notesMaxCount` 控制条数 |
| 长期记忆 | 开启 `enableLongTermMemory` 后，`services/memory-store.ts` 管理本机 Gomory 和旧 Rememori 数据迁移。Gomory 的模型地址和密钥须成对有效，否则一起回退到聊天配置。概要变更前先保存非空旧概要，失败时保留原概要和消息。`get_memory` 批量检索有向关系 |
| 会话快照 | `agent/session-store.ts` 在 `enableSessionSnapshot` 开启时串行、原子写入 `data/sessions/`。保存记录器、计划、待处理唤醒和用量统计。启动时读取，首次使用时恢复。每轮结束及会话回收后保存，退出时等待写入完成 |
| 计划与定时任务 | `manage_plan` 和 `#plan` 共用 `agent/plan.ts` 的 PlanBoard。`services/scheduler.js` 持久化到 `data/schedule.json`，到期后 `services/wake.js` 解析 Adapter，同一会话的唤醒串行执行 |

会话池上限 50，空闲 24 小时回收。回收后仍可从快照恢复。`#clear` 清空消息与中期概要并重新保存，只有消息、概要、计划和待处理唤醒都为空时才删除快照。快照只保存当前状态，不承担完整历史归档。

## 面板、桌面与发布

- **面板 API** 在 `api/actions/` 注册动作，由 `api/actions/index.ts` 加载，`api/router.ts` 分发。向浏览器开放新动作时同步检查 Web BFF 的转发白名单。令牌留在服务端，`shutdown` 仅用于直连管理 API，不加入 BFF 白名单。
- **桌面端** 使用 Electron 主进程、preload 和 React 渲染层。主进程维护后端 WS、IPC、设置及本地 Core 生命周期。客户端本地聊天记录与 Core 会话快照分别保存。共享组件由 `@cith/ui` 直接导出源码，交给消费端 Vite 编译，品牌色沿用组件内联约定。
- **内置 Core** 由 `scripts/stage-desktop-core.js` 从构建结果装配到 `core-bundle/`，排除密钥和运行数据。生产依赖归档为 `node_modules.tar` 并生成校验清单。安装包中入口位于 `resources/core/index.js`，主进程准备依赖后以 `ELECTRON_RUN_AS_NODE` 启动子进程。
- **Docker** 使用 `docker compose run --rm core setup` 初始化，`docker compose up -d` 启动。默认只映射 OneBot 和桌面端口到宿主机回环地址。改部署逻辑时同时检查 `Dockerfile`、`.dockerignore`、`compose.yaml`、`docker/entrypoint.sh` 和 `docker/setup.ts`。

### 桌面版本由编码代理负责

一批改动只要改变桌面客户端或内置 Core 的用户可见行为、修复问题，或影响安装和启动，就在同一批更新 `packages/desktop/package.json` 的 `version` 和根 `package-lock.json` 的桌面 workspace 版本。修复默认递增补丁号，新功能和破坏性改动按语义化版本及发布计划选择次版本或主版本。

从根目录运行 `npm version patch --workspace packages/desktop --no-git-tag-version`，需要时替换为 `minor` 或 `major`，检查清单和锁文件差异。仅修改普通文档或测试时不改版本。内部提示词和技能文件属于运行时资源。

### CI 的验证范围

- `.github/workflows/tests.yml` 在 Ubuntu、Node 24 上安装依赖并运行 `npm test`，也供其他工作流调用。
- `.github/workflows/docker-linux.yml` 在测试后构建镜像，检查配置隔离、初始化、启动、重建后保留本地提示词和 SIGTERM 退出。符合发布条件时推送到 GHCR。
- `.github/workflows/desktop-windows.yml` 监听桌面、内置 Core、共享 UI 和打包相关变更。Windows 构建运行全量测试，校验内置 Core、依赖归档和更新配置。工作流把运行编号加到桌面基础版本的补丁号上，发布 `desktop-v<版本>`，本地不要预加运行编号。
