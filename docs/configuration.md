# 通用配置

[使用索引](../README.md#快速开始)

两层，`git pull` 永不覆盖用户配置：

- `packages/core/config.js` —— 默认值层，随仓库分发，可提交
- `packages/core/config.json` —— 用户配置层，**gitignored**（可用 `CITH_CONFIG` 指向仓库外的文件）

Core 启动时会创建缺失的配置文件，并将缺少的字段（包括 `web` 等对象内的字段）写入默认值。已有字段、数组和注释键会保留。配置文件完整时无需重新写入。

合并规则：标量与数组整体覆盖；普通对象只覆盖写了的字段；`mcpServers` 是唯一按 `name` 增量合并的数组；`members` 写成 `{"QQ号": "昵称"}`；`$` / `_` 开头的键是注释；解析失败直接中止启动，不静默降级。旧版大写键自动迁移为 camelCase。

运行期 `config` 由 Proxy 包裹，顶层键赋值会读-改-写回 `config.json`（面板热改即走这里）。启动自检会检查关键项是否仍是模板占位符，把「致命 / 提示」两级问题写入面板「运行状态」页——避免配置没填对却看着一切正常。

主要配置项（完整默认值见 [config.js](../packages/core/config.js)）：

| 配置项 | 说明 |
|--------|------|
| `logLevel` | Core 最低日志级别，默认 `INFO`。支持 `DEBUG`、`INFO`、`WARN`、`ERROR`，忽略大小写，无效值回退到 `INFO`，重启生效 |
| `wsPort` / `token` | OneBot 反向 WS 端口（默认 8080）与 NapCat 鉴权 token |
| `napcatHttpHost` | NapCat HTTP API 地址（默认 `127.0.0.1:3000`，取图片等走这里） |
| `owner` / `selfId` | 管理员 ID / 机器人 QQ 号 |
| `targetGroupId` / `targetUserId` | 目标群 / 用户白名单（管理员在目标会话发 `#bind` 可自动加入） |
| `llmApiUrl` / `aiApiKey` / `chatModel` | 文本模型端点、密钥与模型名（OpenAI 兼容） |
| `visionApiKey` / `visionModel` | 识图模型（缺省回落文本模型配置） |
| `notesMaxCount` | 全局笔记条数上限（正整数，默认 50）。笔记维护时优先由模型删减，6 次维护请求用完后仍超限则删除最早添加的多余笔记 |
| `enableLongTermMemory` | 启动 Gomory 本地服务（默认开，重启生效）。中期概要变化时，将上一版完整概要交给配置的文本模型提取长期记忆。首次生成概要时跳过，写入失败则保留原消息和旧概要。 |
| `web` | 面板 API：`port`（2145）/ `path` / `token` / `logBufferSize` |
| `desktopPort` | 桌面客户端 WS 端口（默认 2147，token 与 NapCat 共用） |
| `shellGate` / `guard*` | `run_shell` 门禁模式（`guard` / `open`）与 guard 模型端点 |
| `mcpServers` | MCP Server 列表（默认自带无需凭据的 `websearch`；当前运行时已解耦未接入，仅保留配置项） |

## Gomory 本地服务

开启后，Core 在后台检查 GitHub 最新发布（含预发行版），为 Windows 或 Linux x64 下载并校验 SHA-256。程序、版本记录与数据库存放在数据根下的 `data/gomory/`。离线时可复用已校验的本地版本。服务仅监听本机动态端口，随 Core 退出。

首次迁移前请停止使用同一份记忆文件的旧核心。Gomory 就绪后自动检查数据根下的 `data/rememori/memory.mem`，旧配置指定了 `memoryStorePath` 时以该路径为准。有效记忆按时间从早到晚分批提交给 Gomory 配置的模型，可能产生模型费用。创建时间写入文本，图谱更新时间由 Gomory 生成。关闭长期记忆可跳过自动迁移。

每批成功后保存进度，失败时保留源文件并在下次启动时续传。所有批次收到成功回执后，源文件改名为 `*.mem.migrated`，已有同名备份时追加唯一后缀。回执仅表示模型处理完成，不能保证每条事实都会生成关系。请保留备份。

Gomory 提取记忆时优先使用 `gomoryModel`，留空沿用 `chatModel`。模型名独立于地址和密钥，接口回退时仍使用指定的模型名。可同时设置 `gomoryApiUrl` 和 `gomoryApiKey`，重启 Core 后生效。地址支持 OpenAI 兼容的 HTTP(S) 基础地址或完整的 `/chat/completions` 地址。任一项缺失或格式无效时，两项一起回退到 `llmApiUrl` 和 `aiApiKey`。启动时只检查配置格式，服务端鉴权失败不会自动切换端点。

## 个性提示词

在 Web 面板的「个性提示词」或桌面客户端的「本地核心 → 个性提示词」中设置称呼、语气和答复偏好。同一 Core 的所有会话共用一份，保存后下一轮生效，清空并保存即可停用。

首次保存时，程序在当前数据根（可用 `CITH_DATA` 指定）创建 `prompts/personality.md`，后续保存保留一份 `.bak`。该文件不由 Git 跟踪，也不随构建分发。内部的 `prompts/system.md` 仍按原路径逐轮读取，管理界面不提供读写。非空的个性提示词作为独立的 `system` 消息紧随其后，排在技能列表之前。

## 运行日志

默认记录服务启停、连接变化、审批和定时任务等事件。可恢复的异常或功能降级记为 `WARN`，请求失败、投递全部失败和关键配置缺失记为 `ERROR`。排查单次对话时，可在 `config.json` 中设置 `"logLevel": "DEBUG"`，查看模型和工具耗时、消息投递数和记忆命中数。

终端和 Web 面板使用相同的单行摘要，每条正文最多 240 个字符。聊天正文、工具参数与结果、模型原始响应和记忆内容不写入运行日志。桌面端的工具详情和 `toolOutput` 控制的聊天提示独立保留。微信扫码链接只在本地终端或桌面端显示，不受日志级别影响。
