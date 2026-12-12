import { mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { randomUUID } from "node:crypto";
import { fileURLToPath } from "node:url";
import { dirname, join, resolve } from "node:path";
import { createLogger } from "./utils/log-output.ts";

const __dirname = dirname(fileURLToPath(import.meta.url));

/** 用户配置层路径：默认与 config.js 同目录，可用 CITH_CONFIG 指向仓库外 */
const userConfigPath = process.env.CITH_CONFIG
    ? resolve(process.env.CITH_CONFIG)
    : join(__dirname, "config.json");

/** mcpServers 里 command 的占位符：JSON 无法表达 process.execPath */
const NODE_PLACEHOLDER = "$NODE";

const DEFAULT_NOTES_MAX_COUNT = 50;

/** 不参与自动持久化的键：Map 结构 / 含机器相关占位符，落盘会把本地值写死 */
const NO_PERSIST_KEYS = new Set(["members", "mcpServers"]);

/** 可持久化但需重启才生效的键，落盘时提示 */
const RESTART_KEYS = new Set([
    "logLevel",
    "aiApiKey", "visionApiKey", "githubToken", "token", "memoryEmbedApiKey", "guardApiKey",
]);


const baseConfig = {
    // ========== 服务与接入 ==========

    /** 最低日志级别：DEBUG / INFO / WARN / ERROR */
    logLevel: "INFO",

    /** OneBot 反向 WebSocket 服务端口 */
    wsPort: 8080,

    /** 桌面客户端 WebSocket 服务端口（DesktopServer 自开 WS，鉴权与 NapCat 共用 token） */
    desktopPort: 2147,

    desktopMarkdown: false,

    wechatStorageDir: ".wechatbot",

    /** 是否启动 OneBot 反向 WS 服务（QQ 接入） */
    enableOnebot: true,

    /** 是否启动微信接入（无凭证时会无限重试登录，桌面端本地模式建议按需开关） */
    enableWechat: true,

    /**
     * 接入鉴权 token
     */
    token: "your_token_here",

    /** 面板 API 服务（Bot 侧，仅绑定 127.0.0.1） */
    web: {
        port: 2145,
        path: "/api/v1/ws",
        token: "114514",
        logBufferSize: 1000,
    },

    // ========== 会话白名单 ==========

    /** 目标群 ID */
    targetGroupId: ["your_group_id"],

    /** 目标用户 ID（私聊） */
    targetUserId: ["your_user_id"],

    // ========== 身份 ==========

    /** 机器人自身 QQ 号 */
    selfId: "your_bot_qq",

    /** 管理员 ID 列表 */
    owner: ["your_owner_qq"],

    /**
     * QQ 号 → 群昵称 映射表
     * 用于在 AI 对话上下文中显示发言人名称
     */
    members: new Map([]),

    // ========== 模型 ==========

    /** 文本模型 API 地址（OpenAI 兼容协议） */
    llmApiUrl: "https://workspace.aliyuncs.com/v1/chat/completions",

    /** 视觉模型 API 地址 */
    llmVisionApiUrl: "https://workspace.aliyuncs.com/v1/chat/completions",

    /** 文本模型 API Key */
    aiApiKey: "your_ai_api_key",

    /** 视觉模型 API Key */
    visionApiKey: "your_vision_api_key",

    /** 聊天模型名称 */
    chatModel: "deepseek-v4.1-flash-1017",

    /** 识图模型名称 */
    visionModel: "deepseek-v4.1-flash-1017",

    /** 模型接口超时（毫秒） */
    llmTimeout: 60000,

    /** guard 模型 API 地址（run_shell 安全审查用，留空则用 llmApiUrl） */
    guardApiUrl: "",

    /** guard 模型 API Key（留空则用 aiApiKey） */
    guardApiKey: null,

    /** guard 模型名称：留空表示未启用 guard，非管理员的 run_shell 调用逐条挂起等确认 */
    guardModel: "",

    // ========== 对话行为 ==========

    /** 主动聊天触发阈值：无 @ 的消息累计多少条后唤醒 */
    proactiveChatLimit: 25,

    /** 主动聊天开关 */
    enableProactiveChat: true,

    /** 是否在播报工具调用 */
    toolOutput: false,

    /** 工具调用超时（毫秒，默认 3 分钟）：到点放弃等待，run_shell 会强制终止子进程树；0 表示不限 */
    toolTimeout: 180000,

    /** 收敛轮数：Agent 每跑满这么多轮工具批次就到一次收敛点，该轮强制模型只能调用发言工具汇报，汇报后继续循环直到模型自己结束 */
    toolChainConvergeRounds: 30,

    /** 工作阈值（token）：Agent 循环内上下文超出时折叠最旧的工具调用痕迹，降至一半以下 */
    contextBudgetTokens: 24000,

    /** 聊天阈值（token）：一轮 Agent 结束后上下文仍超出则后台摘要，压缩较旧的对话 */
    chatSummaryThresholdTokens: 12000,

    /** 会话快照开关：每轮结束把会话当前状态落盘 data/sessions/，重启后按需恢复 */
    enableSessionSnapshot: true,

    /** 全局笔记条数上限：维护轮次用完后删除最早添加的超额笔记 */
    notesMaxCount: DEFAULT_NOTES_MAX_COUNT,

    // ========== 长期记忆（rememori） ==========

    /** 长期记忆开关 */
    enableLongTermMemory: true,

    /** 记忆文件路径 */
    memoryStorePath: "data/rememori/memory.mem",

    /**
     * embedding 提供方：
     * - "ollama"：本地 Ollama（memoryOllamaUrl + memoryEmbedModel）
     * - "openai"：任意 OpenAI 兼容 /embeddings 接口（memoryEmbedBaseUrl + memoryEmbedApiKey + memoryEmbedModel）
     */
    memoryEmbedProvider: "ollama",

    /** Ollama 服务地址（memoryEmbedProvider 为 "ollama" 时生效） */
    memoryOllamaUrl: "http://localhost:11434",

    /** OpenAI 兼容接口地址（memoryEmbedProvider 为 "openai" 时生效），留空则用 OpenAI 官方 */
    memoryEmbedBaseUrl: "",

    /** OpenAI 兼容接口密钥（memoryEmbedProvider 为 "openai" 时必填） */
    memoryEmbedApiKey: null,

    /** embedding 模型名（ollama 如 bge-m3 */
    memoryEmbedModel: "bge-m3",

    /** 召回：原始余弦相似度底线（换 embedding 模型后需重新实测） */
    memoryMinSimilarity: 0.5,

    /** 召回：最大召回数量 */
    memorySearchTopK: 10,

    /** 召回：时间衰减半衰期（天），0 表示不衰减 */
    memoryHalfLifeDays: 15,

    /** 记忆操作超时（毫秒），避免 Ollama 无响应卡住对话 */
    memoryTimeout: 15000,

    /** 每成功写入多少条记忆执行一次维护（prune + 容量淘汰 + compact），0 表示只在启动时维护 */
    memoryMaintainEveryWrites: 100,

    /** 记忆条数上限：超出部分按 importance 升序、创建时间升序淘汰，0 表示不限 */
    memoryMaxRecords: 2000,

    /** 长期记忆命名空间前缀（后接会话 ID） */
    memoryUserIdPrefix: "SunBot",

    // ========== 工具安全 ==========

    /** run_shell 门禁模式："guard"=所有人经小模型审查，"open"=仅非管理员审查（管理员直通）；未配置 guardModel 时需审查的调用逐条挂起 */
    shellGate: "guard",

    // ========== 外部服务 ==========

    /**
     * MCP Server 配置列表
     *
     */
    mcpServers: [
        {
            name: "websearch",
            description: "联网搜索：search 可传 engines 指定引擎（bing=技术类精准，baidu=中文相关，sogou=中文最全但易限流）；另含 fetchWebContent 抓取网页正文",
            transport: "stdio",
            command: NODE_PLACEHOLDER,
            args: ["node_modules/open-websearch/build/index.js"],
            env: {
                MODE: "stdio",
                PORT: "3030",
                DEFAULT_SEARCH_ENGINE: "baidu",
                ALLOWED_SEARCH_ENGINES: "bing,baidu,sogou",
                OPEN_WEBSEARCH_QUIET_STARTUP: "true",
            },
        },
    ],

    /** GitHub API Token（skill-manager 安装技能、GitHub MCP 使用） */
    githubToken: null,
};

const defaultUserConfig = { ...baseConfig, members: Object.fromEntries(baseConfig.members) };

/** 普通对象判断（排除 Map 等内置类型）：决定是否做一层合并 */
function isPlainObject(value) {
    if (value === null || typeof value !== "object" || Array.isArray(value)) return false;
    const proto = Object.getPrototypeOf(value);
    return proto === Object.prototype || proto === null;
}

/** JSON 不支持注记：约定以 $ 或 _ 开头的键只作说明，不进入配置 */
function isCommentKey(key) {
    return key.startsWith("$") || key.startsWith("_");
}

/** members 在 config.json 里是普通对象，运行期需要 Map */
function toMemberMap(raw) {
    if (!isPlainObject(raw)) return new Map();
    return new Map(
        Object.entries(raw)
            .filter(([id]) => !isCommentKey(id))
            .map(([id, name]) => [id, typeof name === "string" ? name : String(name)]),
    );
}

/** mcpServers.command 写 $NODE 时换成本进程 node，避免在 JSON 里写死绝对路径 */
function resolveMcpServer(server) {
    if (!isPlainObject(server) || server.command !== NODE_PLACEHOLDER) return server;
    return { ...server, command: process.execPath };
}

/** 默认配置里的 MCP 项与 config.json 共用同一套占位符，在合并用户配置前先行还原 */
baseConfig.mcpServers = baseConfig.mcpServers.map(resolveMcpServer);

/** members 在加载期转 Map；owner 兼容旧版单值 / 数字写法，统一归一化为字符串数组 */
function normalizeValue(key, value) {
    if (key === "members") return toMemberMap(value);
    if (key === "owner") {
        if (value == null) return [];
        return Array.isArray(value) ? value.map(String) : [String(value)];
    }
    return value;
}

/**
 * mcpServers 增量合并
 */
function mergeMcpServers(userList, baseList) {
    if (!Array.isArray(userList)) return baseList;

    const merged = [];
    const seen = new Set();
    for (const item of userList) {
        if (!isPlainObject(item) || typeof item.name !== "string" || item.name === "") {
            configLogger.warn("[配置] 已忽略缺少 name 的 mcpServers 项");
            continue;
        }
        if (seen.has(item.name)) {
            configLogger.warn(`[配置] mcpServers 名称重复，已忽略后一项：${item.name}`);
            continue;
        }
        seen.add(item.name);
        const server = resolveMcpServer(item);
        if (server.disabled !== true) merged.push(server);
    }
    for (const base of baseList) {
        if (!seen.has(base.name)) merged.push(base);
    }
    return merged;
}

/**
 * 把用户配置叠加到默认值；
 * 两边都是普通对象时合并一层
 */
function mergeUserConfig(target, source) {
    for (const [key, raw] of Object.entries(source)) {
        if (isCommentKey(key)) continue;
        if (key === "mcpServers") {
            target.mcpServers = mergeMcpServers(raw, target.mcpServers ?? []);
            continue;
        }
        const value = normalizeValue(key, raw);
        target[key] = isPlainObject(target[key]) && isPlainObject(value)
            ? { ...target[key], ...value }
            : value;
    }
}

/** 读取用户配置；文件损坏时抛错，由调用方决定是退出还是拒绝落盘 */
function readUserConfigFile() {
    const text = readFileSync(userConfigPath, "utf8").replace(/^\uFEFF/, "");
    let data;
    try {
        data = JSON.parse(text);
    }
    catch (e) {
        // JSON.parse 的错误可能包含配置原文，只保留位置。
        const position = e.message.match(/position (\d+)/)?.[1];
        throw new Error(position ? `JSON 解析失败（位置 ${position}）` : "JSON 解析失败");
    }
    if (!isPlainObject(data)) throw new Error("顶层必须是 JSON 对象");
    return data;
}

function readUserConfigIfPresent() {
    try {
        return readUserConfigFile();
    }
    catch (err) {
        if (err.code === "ENOENT") return null;
        throw err;
    }
}

function writeUserConfigFile(data) {
    mkdirSync(dirname(userConfigPath), { recursive: true });
    const tmp = `${userConfigPath}.${randomUUID()}.tmp`;
    try {
        writeFileSync(tmp, `${JSON.stringify(data, null, 2)}\n`, { encoding: "utf8", mode: 0o600, flag: "wx" });
        renameSync(tmp, userConfigPath);
    }
    finally {
        rmSync(tmp, { force: true });
    }
}

function fillMissingDefaults(target, defaults) {
    let changed = false;
    for (const [key, value] of Object.entries(defaults)) {
        if (!Object.hasOwn(target, key)) {
            target[key] = value;
            changed = true;
        }
        else if (isPlainObject(value) && isPlainObject(target[key]) && fillMissingDefaults(target[key], value)) {
            changed = true;
        }
    }
    return changed;
}

export function ensureUserConfig() {
    const snapshot = readUserConfigIfPresent() ?? {};
    if (!fillMissingDefaults(snapshot, defaultUserConfig)) return false;
    writeUserConfigFile(snapshot);
    return true;
}

let userConfig;
try {
    userConfig = readUserConfigIfPresent();
}
catch (e) {
    // 静默忽略会让程序带着占位符密钥启动，比启动失败更危险
    createLogger("ERROR").error(`[配置] 用户配置无法解析，已中止启动：${userConfigPath}`, e);
    process.exit(1);
}
const configLogger = createLogger(userConfig?.logLevel);
if (userConfig) mergeUserConfig(baseConfig, userConfig);

/**
 * 运行期热改落盘（面板 set_config 等）：
 * 读-改-写整个文件，保留用户手写的其他键
 */
function persistKey(key, value) {
    let snapshot;
    try {
        snapshot = readUserConfigFile();
    }
    catch (e) {
        configLogger.error(`[配置] ${key} 仅本次运行生效，无法解析 ${userConfigPath}，已拒绝覆盖`, e);
        return;
    }
    snapshot[key] = value;
    writeUserConfigFile(snapshot);
    if (RESTART_KEYS.has(key)) configLogger.info(`[配置] ${key} 需要重启后生效`);
}

// 用 Proxy 包裹导出：只定义 set，读自动透传到 target。
// 所有对 config 顶层键的赋值都会自动落盘，调用点无需任何改动。
const config = new Proxy(baseConfig, {
    set(target, key, value) {
        target[key] = value; // 内存立即生效

        if (typeof key !== "string" || NO_PERSIST_KEYS.has(key)) {
            return true; // 这些键只改内存，不落盘
        }

        try {
            JSON.stringify(value); // 序列化前校验，坏值不落盘
        }
        catch (e) {
            configLogger.error(`[配置] ${key} 无法序列化，已忽略持久化`, e);
            return true;
        }

        persistKey(key, value);
        return true;
    },
});

export default config;
