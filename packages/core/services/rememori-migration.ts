import { createHash, randomUUID } from "node:crypto";
import { createReadStream } from "node:fs";
import { lstat, readFile, realpath, rename, rm, writeFile } from "node:fs/promises";
import { extname, join, relative, isAbsolute, sep } from "node:path";
import { createInterface } from "node:readline";
import { baseDir, resolveSrcPath } from "../utils/file-security.js";
import logger from "../utils/logger.js";

const BATCH_SIZE = 20;
const BATCH_CHARS = 8000;

interface Fact {
    text: string;
    createdAt: number;
}

async function statIfPresent(path: string) {
    try {
        return await lstat(path);
    } catch (err) {
        if ((err as NodeJS.ErrnoException).code === "ENOENT") return undefined;
        throw err;
    }
}

async function readFacts(path: string, signal: AbortSignal): Promise<Fact[]> {
    const live = new Map<string, Fact>();
    const stream = createReadStream(path, { encoding: "utf8", signal });
    const lines = createInterface({ input: stream, crlfDelay: Infinity });
    let number = 0;
    try {
        for await (const line of lines) {
            number++;
            if (!line.trim()) continue;
            // 解析异常可能包含私密原文，日志仅报告行号。
            const invalid = new Error(`旧记忆第 ${number} 行格式错误`);
            let entry;
            try { entry = JSON.parse(line.trim()); } catch { throw invalid; }
            if (typeof entry?.id !== "string" || !entry.id) throw invalid;
            if (entry.op === "del") {
                live.delete(entry.id);
                continue;
            }
            if (entry.op !== "add" || typeof entry.text !== "string" || !entry.text.trim()
                || !Number.isSafeInteger(entry.createdAt) || !Number.isFinite(new Date(entry.createdAt).getTime())) {
                throw invalid;
            }
            live.set(entry.id, { text: entry.text, createdAt: entry.createdAt });
        }
    } finally {
        stream.destroy();
    }
    return [...live.values()].sort((a, b) => a.createdAt - b.createdAt);
}

async function loadOffset(path: string, digest: string, count: number): Promise<number> {
    let raw;
    try {
        raw = await readFile(path, "utf8");
    } catch (err) {
        if ((err as NodeJS.ErrnoException).code === "ENOENT") return 0;
        throw err;
    }
    const state = JSON.parse(raw);
    if (state.digest !== digest) return 0;
    if (!Number.isSafeInteger(state.offset) || state.offset < 0 || state.offset > count) {
        throw new Error("旧记忆迁移进度异常");
    }
    return state.offset;
}

export async function migrateRememori(
    legacyPath: string,
    dir: string,
    submit: (text: string) => Promise<string>,
    signal: AbortSignal,
): Promise<void> {
    const { fullPath } = resolveSrcPath(legacyPath);
    if (!fullPath || extname(fullPath).toLowerCase() !== ".mem") throw new Error("旧记忆路径无效");
    const initial = await statIfPresent(fullPath);
    if (!initial) return;
    const local = relative(await realpath(baseDir), await realpath(fullPath));
    if (!initial.isFile() || isAbsolute(local) || local.startsWith(".." + sep)) {
        throw new Error("旧记忆必须是数据根内的普通文件");
    }

    const facts = await readFacts(fullPath, signal);
    const digest = createHash("sha256").update(JSON.stringify(facts)).digest("hex");
    const progress = join(dir, "rememori-progress.json");
    let offset = await loadOffset(progress, digest, facts.length);
    logger.info(`检测到旧记忆，共 ${facts.length} 条，已提交 ${offset} 条`);
    while (offset < facts.length) {
        signal.throwIfAborted();
        let batch = "";
        const start = offset;
        while (offset < facts.length && offset - start < BATCH_SIZE) {
            const fact = facts[offset];
            const line = `[${new Date(fact.createdAt).toISOString()}] ${fact.text}`;
            if (batch && batch.length + 1 + line.length > BATCH_CHARS) break;
            batch += (batch ? "\n" : "") + line;
            offset++;
        }
        const receipt = await submit(batch);
        if (receipt.trim() !== "Data pushed successfully") throw new Error("Gomory 未确认旧记忆写入");
        const tmp = progress + "." + randomUUID() + ".tmp";
        try {
            await writeFile(tmp, JSON.stringify({ digest, offset }), { flag: "wx", flush: true });
            await rename(tmp, progress);
        } finally {
            await rm(tmp, { force: true });
        }
        logger.info(`旧记忆迁移进度 ${offset}/${facts.length}`);
    }

    signal.throwIfAborted();
    const current = await lstat(fullPath);
    if (current.ino !== initial.ino || current.size !== initial.size || current.mtimeMs !== initial.mtimeMs) {
        throw new Error("迁移期间旧记忆文件已变化，保留原文件");
    }
    let archive = fullPath + ".migrated";
    if (await statIfPresent(archive)) archive += "." + randomUUID();
    await rename(fullPath, archive);
    await rm(progress, { force: true });
    logger.info(`旧记忆迁移完成，原文件已重命名为 ${archive}`);
}
