import { readFileSync } from "node:fs";
import type { ChatMessage } from "../agent/types.ts";
import { baseDir, resolveSrcPath } from "../utils/file-security.js";
import logger from "../utils/logger.js";
import { readPersonalityPrompt } from "./personality-prompt.ts";

/** 内部系统提示词只在组装上下文时读取，管理接口不提供读写。 */
export const PROMPT_REL_PATH = "prompts/system.md";
let systemWarned = false;
let personalityWarned = false;

export function readSystemPrompt(): string {
    try {
        const path = resolveSrcPath(PROMPT_REL_PATH);
        if (!path.fullPath) throw new Error(path.error);
        const text = readFileSync(path.fullPath, "utf8");
        systemWarned = false;
        return text;
    }
    catch {
        if (!systemWarned) logger.warn(`系统提示词文件不存在或不可读：${PROMPT_REL_PATH}（本回合不注入系统提示词）`);
        systemWarned = true;
        return "";
    }
}

/** 主对话和笔记维护每次组装时重读，两条提示词相邻且位于其他上下文之前。 */
export function readPromptMessages(): ChatMessage[] {
    const messages: ChatMessage[] = [];
    const system = readSystemPrompt();
    if (system !== "") messages.push({ role: "system", content: system });
    try {
        const personality = readPersonalityPrompt(baseDir);
        if (personality.trim()) messages.push({ role: "system", content: personality });
        personalityWarned = false;
    }
    catch (err) {
        if (!personalityWarned) logger.warn("个性提示词不可读，本回合已跳过", err);
        personalityWarned = true;
    }
    return messages;
}
