import OpenAI from "openai";
import config from "../config.js";
import logger from "../utils/logger.js";
import type { ToolCall, ToolDefinition } from "./types.ts";
import { recordUsage } from "../services/token-usage.ts";

/** 发给模型的一条请求消息（content 可以是字符串，也可以是视觉模型要求的段数组） */
export interface LlmMessage {
    role: string;
    content?: unknown;
    tool_calls?: ToolCall[];
    tool_call_id?: string;
}

export interface LlmResponseMessage {
    content?: string | null;
    tool_calls?: ToolCall[];
}

export interface LlmUsage {
    model: string;
    inputTokens: number;
    outputTokens: number;
    cachedTokens: number;
    totalTokens: number;
}

export interface LlmResult {
    message: LlmResponseMessage;
    usage: LlmUsage | null;
}

export type LlmMode = "chat" | "vision" | "guard";
const MODE_LABELS: Record<LlmMode, string> = { chat: "对话", guard: "命令审查", vision: "识图" };

export type LlmToolChoice = { type: "function"; function: { name: string } };

export interface CallLlmOptions {
    model: string;
    messages: LlmMessage[];
    temperature?: number;
    responseFormat?: { type: "json_object" | "text" };
    tools?: ToolDefinition[];
    toolChoice?: LlmToolChoice;
    signal?: AbortSignal;
    mode?: LlmMode;
    /** 后台维护失败只影响本次维护，按警告报告。 */
    maintenance?: "笔记维护" | "上下文摘要";
}


const clients = new Map<string, OpenAI>();

function resolveEndpoint(mode: LlmMode): { url: string; apiKey: string } {
    switch (mode) {
        case "vision":
            return { url: config.llmVisionApiUrl, apiKey: config.visionApiKey };
        case "guard":
            return { url: config.guardApiUrl || config.llmApiUrl, apiKey: config.guardApiKey || config.aiApiKey };
        default:
            return { url: config.llmApiUrl, apiKey: config.aiApiKey };
    }
}

/** 把配置里的完整 endpoint 地址归一化为 SDK 需要的 baseURL（去掉尾部 /chat/completions 与多余斜杠） */
function normalizeBaseURL(url: string): string {
    return url.replace(/\/chat\/completions\/?$/, "").replace(/\/+$/, "");
}

function getClient(mode: LlmMode): OpenAI {
    const { url, apiKey } = resolveEndpoint(mode);
    const baseURL = normalizeBaseURL(url);
    const cacheKey = `${baseURL}|${apiKey}`;
    let client = clients.get(cacheKey);
    if (!client) {
        client = new OpenAI({ baseURL, apiKey, timeout: config.llmTimeout });
        clients.set(cacheKey, client);
    }
    return client;
}

function buildRequestBody({ model, messages, temperature, responseFormat, tools, toolChoice }: CallLlmOptions) {
    return {
        model,
        messages: messages as unknown as OpenAI.Chat.ChatCompletionMessageParam[],
        ...(temperature !== undefined && { temperature }),
        ...(responseFormat && { response_format: responseFormat }),
        ...(tools && { tools: tools as unknown as OpenAI.Chat.ChatCompletionTool[] }),
        ...(toolChoice && { tool_choice: toolChoice as unknown as OpenAI.Chat.ChatCompletionToolChoiceOption }),
    };
}

function normalizeUsage(model: string, u: OpenAI.Chat.ChatCompletion["usage"]): LlmUsage | null {
    if (!u) return null;
    const inputTokens = u.prompt_tokens ?? 0;
    const outputTokens = u.completion_tokens ?? 0;
    return {
        model,
        inputTokens,
        outputTokens,
        cachedTokens: u.prompt_tokens_details?.cached_tokens ?? 0,
        totalTokens: u.total_tokens ?? inputTokens + outputTokens,
    };
}

/** SDK 返回消息 → 项目内 LlmResponseMessage */
function toLlmMessage(message: OpenAI.Chat.ChatCompletionMessage): LlmResponseMessage {
    const result: LlmResponseMessage = {};
    if (message.content) result.content = message.content;
    if (message.tool_calls) {
        result.tool_calls = message.tool_calls
            .filter((call): call is OpenAI.Chat.ChatCompletionMessageFunctionToolCall => call.type === "function")
            .map((call) => ({
                id: call.id,
                function: { name: call.function.name, arguments: call.function.arguments },
            }));
    }
    return result;
}

function toErrorText(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
}

/**
 * 调用 LLM 聊天补全接口
 * @returns 成功返回 { message, usage }，失败返回错误字符串
 */
export async function callLLM(options: CallLlmOptions): Promise<LlmResult | string> {
    const { signal, mode = "chat" } = options;
    const startedAt = Date.now();
    const purpose = options.maintenance ?? (options.toolChoice ? "强制发言" : MODE_LABELS[mode]);
    const logFailure = options.maintenance || options.toolChoice || mode === "guard" ? logger.warn : logger.error;
    try {
        const completion = await getClient(mode).chat.completions.create(buildRequestBody(options), { signal });

        const rawMessage = completion.choices?.[0]?.message;
        if (!rawMessage) {
            logFailure(`LLM [${purpose}] 返回格式异常，缺少消息（${options.model}）`);
            return "LLM 返回格式异常";
        }

        // 归一化 usage 后交给统计模块统一累加（识图、摘要等链路同样覆盖）
        const usage = normalizeUsage(options.model, completion.usage);
        if (usage && usage.totalTokens > 0) recordUsage(usage);
        const message = toLlmMessage(rawMessage);
        logger.debug(`LLM [${purpose}] ${options.model} 耗时 ${Date.now() - startedAt} 毫秒，工具调用 ${message.tool_calls?.length ?? 0} 次`);
        return { message, usage };
    }
    catch (err) {
        if (signal?.aborted) return "已中断";
        // 兼容端点可能把完整请求或响应正文拼进错误消息，日志只取错误类型和状态码。
        const status = (err as { status?: unknown } | null)?.status;
        const reason = typeof status === "number" ? `HTTP ${status}` : err instanceof Error ? err.name : "未知错误";
        logFailure(`LLM [${purpose}] ${options.model} 请求失败（${reason}）${options.toolChoice ? "，退回普通请求" : ""}`);
        return "LLM API 调用失败:" + toErrorText(err);
    }
}
