import { join } from "node:path";
import config from "../config.js";
import { baseDir } from "../utils/file-security.js";
import logger from "../utils/logger.js";
import { startGomory } from "./gomory.ts";
import { migrateRememori } from "./rememori-migration.ts";

type Service = Awaited<ReturnType<typeof startGomory>>;

export type MemoryQuery =
    | { subject: string; relation?: string; object?: never }
    | { object: string; relation?: string; subject?: never }
    | { subject: string; object: string; relation?: never };

export interface MemoryQueryResult {
    memories: {
        subject: string;
        relation: string;
        object: string;
        SourceMessageID: number;
        /** 关系更新时间，Unix 秒。 */
        time: number;
    }[];
    messages: { id: number; content: string }[];
}

let service: Service | null = null;
let startup: Promise<void> | undefined;
let migrating = false;
let controller: AbortController | undefined;

/** 仅暴露通过就绪检查的 HTTP 服务地址。 */
export function getMemoryStore(): string | null {
    return service?.baseUrl ?? null;
}

async function post(path: "/push" | "/query", body: string, signal?: AbortSignal): Promise<string> {
    if (!service || !controller || controller.signal.aborted) throw new Error("Gomory 服务未就绪");
    const timeout = AbortSignal.timeout(path === "/push" ? 180_000 : 10_000);
    const signals = [controller.signal, timeout];
    if (signal) signals.push(signal);
    const response = await fetch(service.baseUrl + path, {
        method: "POST",
        headers: { "Content-Type": path === "/push" ? "text/plain; charset=utf-8" : "application/json" },
        body,
        redirect: "error",
        signal: AbortSignal.any(signals),
    });
    if (!response.ok) {
        await response.body?.cancel();
        throw new Error(`Gomory ${path} 请求失败（HTTP ${response.status}）`);
    }
    return response.text();
}

export async function push(history: string, signal?: AbortSignal): Promise<string> {
    if (!history.trim()) throw new Error("Gomory 写入内容不能为空");
    // 避免旧事实在新概要之后写入，覆盖较新的关系。
    if (migrating) {
        await startup;
        signal?.throwIfAborted();
    }
    return post("/push", history, signal);
}

export async function query(queries: readonly MemoryQuery[], signal?: AbortSignal): Promise<MemoryQueryResult> {
    const text = await post("/query", JSON.stringify(queries), signal);
    const invalid = new Error("Gomory /query 响应格式异常");
    let result: MemoryQueryResult;
    try {
        result = JSON.parse(text);
    } catch {
        // JSON 解析错误可能带有原文片段。
        throw invalid;
    }
    if (!Array.isArray(result?.memories) || !Array.isArray(result.messages)
        || !result.memories.every(m => typeof m?.subject === "string" && typeof m.relation === "string"
            && typeof m.object === "string" && Number.isSafeInteger(m.SourceMessageID) && Number.isSafeInteger(m.time))
        || !result.messages.every(m => Number.isSafeInteger(m?.id) && typeof m.content === "string")) {
        throw invalid;
    }
    return result;
}

export function initMemoryStore(legacyPath?: string): Promise<void> {
    if (startup) return startup;
    controller = new AbortController();
    const { signal } = controller;
    const dir = join(baseDir, "data", "gomory");
    startup = startGomory(dir, config, signal)
        .then(async instance => {
            service = instance;
            void instance.closed.then(() => {
                if (service === instance) service = null;
                if (!signal.aborted) logger.warn("Gomory 意外退出，长期记忆服务已断开");
            });
            if (legacyPath && !signal.aborted) {
                migrating = true;
                try {
                    await migrateRememori(legacyPath, dir, text => post("/push", text, signal), signal);
                } catch (err) {
                    if (!signal.aborted) logger.warn("旧记忆迁移未完成，下次启动重试", err);
                } finally {
                    migrating = false;
                }
            }
        })
        .catch(err => {
            if (!signal.aborted) logger.warn("Gomory 启动失败，核心将继续运行", err);
        });
    return startup;
}

export async function closeMemoryStore(): Promise<void> {
    controller?.abort();
    await startup;
    await service?.close();
    service = null;
    startup = undefined;
    controller = undefined;
}
