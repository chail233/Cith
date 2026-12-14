import { join } from "node:path";
import config from "../config.js";
import { baseDir } from "../utils/file-security.js";
import logger from "../utils/logger.js";
import { startGomory } from "./gomory.ts";

type Service = Awaited<ReturnType<typeof startGomory>>;

let service: Service | null = null;
let startup: Promise<void> | undefined;
let controller: AbortController | undefined;

/** 仅暴露通过就绪检查的 HTTP 服务地址。 */
export function getMemoryStore(): string | null {
    return service?.baseUrl ?? null;
}

export function initMemoryStore(): Promise<void> {
    if (startup) return startup;
    controller = new AbortController();
    const { signal } = controller;
    startup = startGomory(join(baseDir, "data", "gomory"), config, signal)
        .then(instance => {
            service = instance;
            void instance.closed.then(() => {
                if (service === instance) service = null;
                if (!signal.aborted) logger.warn("Gomory 意外退出，长期记忆服务已断开");
            });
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
