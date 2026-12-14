import config from "../config.js";
import logger from "../utils/logger.js";
import { push, query } from "../services/memory-store.ts";
import type { MemoryQuery, MemoryQueryResult } from "../services/memory-store.ts";

export async function addMemory(history: string, signal?: AbortSignal): Promise<boolean> {
    if (!config.enableLongTermMemory) return false;
    try {
        await push(history, signal);
        return true;
    } catch (err) {
        logger.warn("长期记忆写入失败", err);
        return false;
    }
}

export async function searchMemory(
    queries: readonly MemoryQuery[],
    signal?: AbortSignal,
): Promise<MemoryQueryResult> {
    if (!config.enableLongTermMemory || !queries.length) return { memories: [], messages: [] };
    try {
        const { memories, messages } = await query(queries, signal);
        const seen = new Set<string>();
        const unique = memories.filter(m => {
            const key = JSON.stringify([m.subject, m.relation, m.object, m.SourceMessageID, m.time]);
            if (seen.has(key)) return false;
            seen.add(key);
            return true;
        });
        return { memories: unique, messages };
    } catch (err) {
        logger.warn("长期记忆查询失败", err);
        return { memories: [], messages: [] };
    }
}
