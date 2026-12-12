import { StdioClientTransport, getDefaultEnvironment } from "@modelcontextprotocol/client/stdio";
import { Client, StreamableHTTPClientTransport } from "@modelcontextprotocol/client";
import { SSEClientTransport } from "@modelcontextprotocol/sdk/client/sse.js";
import config from "../../config.js";
import logger from "../../utils/logger.js";
import type { ToolDefinition } from "../types.ts";


type Logger = typeof logger;


const MAX_TOOL_NAME_LENGTH = 64;
const TOOL_NAME_PREFIX = "mcp_";
const MAX_KEY_LENGTH = MAX_TOOL_NAME_LENGTH - TOOL_NAME_PREFIX.length;
const MAX_TOOL_PART_LENGTH = 40;

/** mcpServers 配置单项（来自 config.json，transport 由 connect 按值分发并校验） */
interface McpServerConfig {
    name: string;
    description?: string;
    transport?: string;
    command?: string;
    args?: string[];
    env?: Record<string, string>;
    url?: string;
    headers?: Record<string, string>;
}

interface McpToolInfo {
    name: string;
    description?: string;
    inputSchema: Record<string, unknown>;
}

export interface DiscoveredTool {
    serverName: string;
    name: string;
    description: string;
    inputSchema: Record<string, unknown>;
}

function sanitizeName(name: unknown): string {
    return String(name).replace(/[^a-zA-Z0-9_-]/g, "_");
}

// key = 服务器名_工具名，只做清洗和必要截断；路由靠 toolServerMap 反查，不解析名字
function toolKey(serverName: unknown, toolName: unknown): string {
    const server = sanitizeName(serverName);
    const tool = sanitizeName(toolName).slice(0, MAX_TOOL_PART_LENGTH);
    return `${server.slice(0, Math.max(MAX_KEY_LENGTH - 1 - tool.length, 1))}_${tool}`;
}


type ClientTransport = Parameters<Client["connect"]>[0];

class McpConnection {
    logger: Logger;
    name: string;
    config: McpServerConfig;
    client: Client | null = null;

    constructor(serverConfig: McpServerConfig, logger: Logger) {
        this.logger = logger;
        this.name = serverConfig.name;
        this.config = serverConfig;
    }

    async connect(): Promise<void> {
        const transportType = this.config.transport ?? "stdio";
        let transport: ClientTransport;
        if (transportType === "stdio") {
            if (!this.config.command) throw new Error(`MCP Server ${this.name} 缺少 command 配置`);
            transport = new StdioClientTransport({
                command: this.config.command,
                // 子进程的原始 stderr 可能包含请求正文，连接失败由管理器统一报告。
                stderr: "ignore",
                args: this.config.args ?? [],
                env: {
                    // process.env 值类型是 string | undefined，SDK 要求 Record<string, string>，先滤掉 undefined
                    ...Object.fromEntries(Object.entries(process.env).filter((e): e is [string, string] => e[1] !== undefined)),
                    ...getDefaultEnvironment(),
                    ...(this.config.env ?? {}),
                },
            });
        }
        else if (transportType === "old_sse") {
            if (!this.config.url) throw new Error(`MCP Server ${this.name} 缺少 url 配置`);
            const transportOptions: { requestInit?: { headers: Record<string, string> } } = {};
            if (this.config.headers) {
                transportOptions.requestInit = { headers: this.config.headers };
            }
            transport = new SSEClientTransport(new URL(this.config.url), transportOptions);
        }
        else if (transportType === "sse") {
            if (!this.config.url) throw new Error(`MCP Server ${this.name} 缺少 url 配置`);
            const transportOptions: { requestInit?: { headers: Record<string, string> } } = {};
            if (this.config.headers) {
                transportOptions.requestInit = { headers: this.config.headers };
            }
            transport = new StreamableHTTPClientTransport(new URL(this.config.url), transportOptions);
        }
        else {
            throw new Error(`不支持的传输类型：${transportType}`);
        }

        this.client = new Client({
            name: `Cith-${this.name}`,
            version: "1.2",
        });

        await this.client.connect(transport);
        this.logger.debug(`已连接 MCP 服务 ${this.name}`);
    }

    async listTools(): Promise<McpToolInfo[]> {
        if (!this.client) return [];
        const result = await this.client.listTools();
        return result.tools;
    }

    async callTool(toolName: string, args: Record<string, unknown>, signal?: AbortSignal): Promise<string> {
        if (!this.client) throw new Error(`MCP Server ${this.name} is not connected`);

        // client v2 的 callTool 是 (params, options) 两参，signal 在 options 里
        const result = await this.client.callTool(
            { name: toolName, arguments: args },
            { signal },
        );

        if (result.content && Array.isArray(result.content)) {
            // 只取文本段；空 content 照原实现返回空串
            const texts: string[] = [];
            for (const item of result.content) {
                if (item.type === "text") texts.push(item.text);
            }
            return texts.join("\n");
        }
        return JSON.stringify(result);
    }

    async close(): Promise<void> {
        if (this.client) {
            await this.client.close();
            this.client = null;
        }
    }
}

export class McpClientManager {
    config: { mcpServers?: McpServerConfig[] };
    logger: Logger;
    connectionFactory: (server: McpServerConfig) => McpConnection;
    connections = new Map<string, McpConnection>();
    /** key → 路由（serverName + 原始工具名） */
    toolServerMap = new Map<string, { serverName: string; toolName: string }>();
    /** 纯工具名 → key；歧义名标记为 null */
    legacyTools = new Map<string, string | null>();
    /** key → server 声明的工具（连接时缓存） */
    _toolCache = new Map<string, McpToolInfo>();
    activeServers = new Set<string>();
    initialized = false;

    constructor(
        config: { mcpServers?: McpServerConfig[] },
        logger: Logger,
        connectionFactory: (server: McpServerConfig) => McpConnection = (server) => new McpConnection(server, logger),
    ) {
        this.config = config;
        this.logger = logger;
        this.connectionFactory = connectionFactory;
    }

    async init(): Promise<void> {
        const servers = this.config.mcpServers ?? [];
        if (servers.length === 0) {
            return;
        }
        for (const serverConfig of servers) {
            let connection: McpConnection | undefined;
            try {
                if (this.connections.has(serverConfig.name)) {
                    this.logger.warn(`MCP服务器名称重复：${serverConfig.name}`);
                    continue;
                }
                connection = this.connectionFactory(serverConfig);
                await connection.connect();
                const tools = await connection.listTools();
                this.connections.set(serverConfig.name, connection);
                this.registerTools(serverConfig.name, tools);
            }
            catch (err) {
                if (connection) {
                    try { await connection.close(); }
                    catch (closeErr) { this.logger.warn(`关闭 MCP 连接失败：${serverConfig.name}`, closeErr); }
                }
                this.connections.delete(serverConfig.name);
                this.logger.warn(`MCP 连接失败，已跳过 ${serverConfig.name}`, err);
            }
        }
        this.initialized = true;
        this.logger.info(`MCP 已连接 ${this.connections.size}/${servers.length} 个服务，发现 ${this.toolServerMap.size} 个工具`);
    }

    registerTools(serverName: string, tools: McpToolInfo[]): void {
        const entries = tools.map((tool) => [toolKey(serverName, tool.name), tool] as const);
        const seen = new Map<string, string>();
        for (const [key, tool] of entries) {
            const existing = this.toolServerMap.get(key);
            if ((existing && (existing.serverName !== serverName || existing.toolName !== tool.name)) ||
                (seen.has(key) && seen.get(key) !== tool.name)) {
                throw new Error(`MCP工具名称冲突：${serverName}/${tool.name}`);
            }
            seen.set(key, tool.name);
        }
        // 该 server 的旧路由先清掉，重连后以最新清单为准
        for (const [key, route] of this.toolServerMap) {
            if (route.serverName === serverName) {
                this.toolServerMap.delete(key);
                this._toolCache.delete(key);
            }
        }
        for (const [key, tool] of entries) {
            this.toolServerMap.set(key, { serverName, toolName: tool.name });
            this._toolCache.set(key, tool);
            const legacy = this.legacyTools.get(tool.name);
            if (legacy === undefined) this.legacyTools.set(tool.name, key);
            else if (legacy !== key && legacy !== null) {
                this.legacyTools.set(tool.name, null);
                this.logger.warn(`MCP工具同名，旧名称不可用：${tool.name}`);
            }
        }
    }

    definition(key: string, tool: McpToolInfo): ToolDefinition {
        return { type: "function", function: {
            name: `${TOOL_NAME_PREFIX}${key}`,
            description: tool.description ?? "",
            parameters: tool.inputSchema ?? {},
        } };
    }

    /** 某服务器的工具定义 */
    toolDefinitionsOf(serverName: string): ToolDefinition[] {
        const definitions: ToolDefinition[] = [];
        for (const [key, route] of this.toolServerMap) {
            if (route.serverName !== serverName) continue;
            const tool = this._toolCache.get(key);
            if (tool) definitions.push(this.definition(key, tool));
        }
        return definitions;
    }


    async callTool(toolName: string, args: Record<string, unknown>, signal?: AbortSignal): Promise<string> {
        const direct = this.toolServerMap.get(toolName);
        const legacyKey = this.legacyTools.get(toolName);
        const legacy = typeof legacyKey === "string" ? this.toolServerMap.get(legacyKey) : undefined;
        if (direct && (legacyKey === null || (legacy && legacyKey !== toolName))) {
            this.logger.warn(`MCP工具名称有歧义：${toolName}`);
            return `MCP工具 ${toolName} 名称有歧义`;
        }
        const route = direct ?? legacy;
        if (route) {
            const { serverName, toolName: originalName } = route;
            const connection = this.connections.get(serverName);
            if (connection) {
                this.logger.debug(`调用 MCP 工具 ${serverName}/${originalName}`);
                return await connection.callTool(originalName, args, signal);
            }
        }
        return `MCP工具 ${toolName} 未找到`;
    }

    /**
     * 全部已连接 server 的工具清单（供扩展工具发现用，读连接时已缓存的定义，不打 RPC）
     * name 带 mcp_ 前缀（与工具定义同名），调用走 callTool(name.slice(4), args)
     */
    listDiscoveredTools(): DiscoveredTool[] {
        if (!this.initialized) return [];
        const result: DiscoveredTool[] = [];
        for (const [key, route] of this.toolServerMap) {
            const tool = this._toolCache.get(key);
            if (tool && this.connections.has(route.serverName)) {
                result.push({
                    serverName: route.serverName,
                    name: `${TOOL_NAME_PREFIX}${key}`,
                    description: tool.description ?? "",
                    inputSchema: tool.inputSchema ?? {},
                });
            }
        }
        return result;
    }
    async shutdown(): Promise<void> {
        for (const [name, connection] of this.connections) {
            await connection.close();
            this.logger.debug(`关闭 MCP 连接 ${name}`);
        }
        this.connections.clear();
        this.toolServerMap.clear();
        this.legacyTools.clear();
        this._toolCache.clear();
        this.activeServers.clear();
        this.initialized = false;
    }

    listServers(): Array<{ name: string; description: string }> {
        return (this.config.mcpServers ?? []).map((server) => {
            return {
                name: server.name,
                description: server.description ?? "",
            };
        });
    }
}

export const mcpClient = new McpClientManager(config, logger);
