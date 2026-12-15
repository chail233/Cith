import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import logger from "../utils/logger.js";
import { prepareGomory } from "./gomory-release.ts";
import { gomoryEndpointMode } from "../utils/gomory-config.ts";

interface ModelConfig {
    llmApiUrl: string;
    aiApiKey: string;
    chatModel: string;
    gomoryApiUrl?: unknown;
    gomoryApiKey?: unknown;
    gomoryModel?: unknown;
}

export function resolveGomorySettings(config: ModelConfig) {
    const url = typeof config.gomoryApiUrl === "string" ? config.gomoryApiUrl.trim() : "";
    const key = typeof config.gomoryApiKey === "string" ? config.gomoryApiKey.trim() : "";
    const custom = gomoryEndpointMode(url, key) === "custom";
    return {
        base_url: (custom ? url : config.llmApiUrl.trim()).replace(/\/chat\/completions\/?(?=[?#]|$)/, ""),
        api_key: custom ? key : config.aiApiKey,
        model: (typeof config.gomoryModel === "string" && config.gomoryModel.trim()) || config.chatModel,
    };
}

async function localPort(): Promise<number> {
    const server = createServer();
    await new Promise<void>((resolve, reject) => {
        server.once("error", reject);
        server.listen(0, "127.0.0.1", resolve);
    });
    const address = server.address();
    await new Promise<void>(resolve => server.close(() => resolve()));
    if (!address || typeof address === "string") throw new Error("无法分配 Gomory 本机端口");
    return address.port;
}

async function launch(executable: string, dir: string, configPath: string, signal: AbortSignal) {
    const port = await localPort();
    const baseUrl = `http://127.0.0.1:${port}`;
    signal.throwIfAborted();
    const child = spawn(executable, [
        "--port", String(port), "--config", configPath, "--data-dir", ".",
        "--shutdown-on-stdin-close", "--shutdown-timeout", "2s",
    ], { cwd: dir, windowsHide: true, stdio: ["pipe", "ignore", "ignore"] });
    const stopped = new AbortController();
    const closed = new Promise<void>(resolve => {
        child.once("error", err => stopped.abort(err));
        child.once("close", code => {
            stopped.abort(new Error(`Gomory 进程退出，退出码 ${code}`));
            resolve();
        });
    });
    child.stdin.on("error", err => logger.debug("Gomory 输入管道已关闭", err));

    async function close() {
        child.stdin.end();
        const timer = setTimeout(() => child.kill("SIGKILL"), 3000);
        try { await closed; } finally { clearTimeout(timer); }
    }

    const ready = AbortSignal.any([signal, stopped.signal, AbortSignal.timeout(15000)]);
    try {
        while (true) {
            ready.throwIfAborted();
            try {
                const response = await fetch(baseUrl + "/query", {
                    method: "POST", body: "[]", signal: ready,
                    headers: { "Content-Type": "application/json" },
                });
                const data = await response.json() as { memories?: unknown; messages?: unknown };
                if (response.ok && Array.isArray(data.memories) && Array.isArray(data.messages)) break;
            } catch {
                // 监听端口准备期间连接可能被拒绝。
            }
            await delay(100, undefined, { signal: ready }).catch(() => ready.throwIfAborted());
        }
        ready.throwIfAborted();
        return { baseUrl, close, closed };
    } catch (err) {
        await close();
        throw err;
    }
}

export async function startGomory(dir: string, model: ModelConfig, signal: AbortSignal) {
    const release = await prepareGomory(dir, signal);
    signal.throwIfAborted();
    const configPath = join(dir, `config-${randomUUID()}.json`);
    const settings = resolveGomorySettings(model);
    try {
        // 密钥不进入命令行，子进程读完配置后立即移除临时文件。
        await writeFile(configPath, JSON.stringify(settings), { flag: "wx", mode: 0o600 });
        const service = await launch(release.path, dir, configPath, signal).catch(err => {
            if (!release.previous || signal.aborted) throw err;
            logger.warn("新版 Gomory 未就绪，尝试上一次成功启动的版本", err);
            return null;
        });
        if (!service) return await launch(release.previous!, dir, configPath, signal);
        await release.activate().catch(err => logger.warn("保存 Gomory 版本信息失败", err));
        logger.info(`Gomory ${release.tag} 已就绪`);
        return service;
    } finally {
        await rm(configPath, { force: true }).catch(err => logger.warn("删除 Gomory 临时配置失败", err));
    }
}
