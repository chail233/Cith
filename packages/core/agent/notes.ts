import { callLLM } from "./client.ts";
import config from "../config.js";
import logger from "../utils/logger.js";
import type Agent from "./Agent.ts";
import type { ChatMessage, ToolCall, ToolContext, ToolModule } from "./types.ts";
import { addNote, deleteNote, getNoteCount, renderNotesBlock, trimNotes, updateNote } from "../services/notes-store.ts";
import { readSystemPrompt } from "../services/prompt-store.ts";
import { renderPlanBlock } from "./plan.ts";

const NOTE_PASS_MAX_ROUNDS = 6;

const NOTES_PASS_PROMPT = [
    "【全局笔记维护】上面是你最近一段对话的完整上下文，它稍后会被摘要压缩，压缩后原文将不再可见。",
    "请回顾这段对话，用笔记工具维护你的全局笔记：",
    "- 自我认知：对自己性格、说话与做事方式、与各成员关系的新认识；",
    "- 想亲自记住的事：承诺、约定、重要事实、经验教训；",
    "- 已有笔记与现实不符、已经过时的、不再需要的，用 update_note 修正或 delete_note 删除。",
    "笔记一条只写一件事，简洁、能脱离上下文单独理解；不要记琐碎闲聊、转瞬即逝的话题和临时的内容。",
    "笔记数量符合上限且没有需要变动的内容时，不要调用任何工具，直接结束。",
].join("\n");

export interface NoteContentParams {
    content?: unknown;
}

export interface NoteIdParams {
    id?: unknown;
}


const noteIdProperty = {
    type: "string",
    description: "笔记编号，见上下文里你的笔记列表（如 n3）",
};
const noteContentProperty = {
    type: "string",
    description: "笔记内容，一条只写一件事，简洁、能脱离上下文单独理解",
};

const addNoteTool = {
    definition: {
        type: "function" as const,
        function: {
            name: "add_note",
            description: "往全局笔记里新增一条你想长期记住的内容（自我认知、承诺约定、重要事实、经验教训）",
            parameters: {
                type: "object",
                properties: { content: noteContentProperty },
                required: ["content"],
            },
        },
    },
    execute: async (param: NoteContentParams, _ctx?: ToolContext) => {
        return addNote(param?.content);
    },
} satisfies ToolModule<NoteContentParams>;

const updateNoteTool = {
    definition: {
        type: "function" as const,
        function: {
            name: "update_note",
            description: "修改一条已有全局笔记的内容",
            parameters: {
                type: "object",
                properties: { id: noteIdProperty, content: noteContentProperty },
                required: ["id", "content"],
            },
        },
    },
    execute: async (param: NoteIdParams & NoteContentParams, _ctx?: ToolContext) => {
        return updateNote(param?.id, param?.content);
    },
} satisfies ToolModule<NoteIdParams & NoteContentParams>;

const deleteNoteTool = {
    definition: {
        type: "function" as const,
        function: {
            name: "delete_note",
            description: "删除一条已过时或不再需要的全局笔记",
            parameters: {
                type: "object",
                properties: { id: noteIdProperty },
                required: ["id"],
            },
        },
    },
    execute: async (param: NoteIdParams, _ctx?: ToolContext) => {
        return deleteNote(param?.id);
    },
} satisfies ToolModule<NoteIdParams>;

const noteTools = [addNoteTool, updateNoteTool, deleteNoteTool];
const noteToolMap = new Map(noteTools.map((t) => [t.definition.function.name, t]));

/**
 * 执行单条笔记工具调用
 * 参数解析与执行异常统一转成错误文本，让模型自我修正
 */
async function execNoteTool(call: ToolCall): Promise<string> {
    const tool = noteToolMap.get(call.function.name);
    if (!tool) return `未知工具 ${call.function.name}`;
    // JSON.parse 返回 any：这里只声明期望的形状，字段类型仍由 notes-store 归一化
    let param: NoteIdParams & NoteContentParams;
    try {
        param = JSON.parse(call.function.arguments) ?? {};
    }
    catch {
        return "参数不是合法 JSON，请按工具定义重新填写";
    }
    try {
        return await tool.execute(param);
    }
    catch (err) {
        return `工具 ${call.function.name} 执行失败：${err instanceof Error ? err.message : String(err)}`;
    }
}


/**
 * 组装维护 pass 的消息列表：复用当前对话上下文，但去除技能清单
 * 稳定段顺序与 Agent.buildMessages 保持一致，末尾附加维护指令
 */
async function buildNoteMessages(agent: Agent): Promise<ChatMessage[]> {
    const messages: ChatMessage[] = [];
    const systemPrompt = readSystemPrompt();
    if (systemPrompt !== "") messages.push({ role: "system", content: systemPrompt });

    const notes = await renderNotesBlock();
    if (notes) messages.push({ role: "system", content: notes });

    const midSummary = agent.memory.getMidSummary();
    if (midSummary) {
        messages.push({ role: "system", content: `对话历史概要:${midSummary}` });
    }

    messages.push(...agent.memory.getAll());

    const activePlan = agent.planBoard.getActive();
    if (activePlan) {
        messages.push({ role: "system", content: renderPlanBlock(activePlan) });
    }

    messages.push({ role: "system", content: NOTES_PASS_PROMPT });
    return messages;
}

export async function runNotesMaintenance(agent: Agent): Promise<void> {
    const threshold = config.chatSummaryThresholdTokens;
    if (!Number.isFinite(threshold) || threshold <= 0) return;
    const estimated = agent.memory.estimatedTokens;
    if (!Number.isFinite(estimated) || estimated <= threshold) return;

    const messages = await buildNoteMessages(agent);
    logger.info("开始笔记维护:", agent.sessionId);

    let calls = 0;
    for (let round = 1; round <= NOTE_PASS_MAX_ROUNDS; round++) {
        const count = await getNoteCount();
        const limit = config.notesMaxCount;
        const excess = count - limit;
        let countPrompt = `当前有 ${count} 条全局笔记，上限为 ${limit} 条。这是第 ${round}/${NOTE_PASS_MAX_ROUNDS} 次维护请求。`;
        if (excess > 0) {
            countPrompt += `已超出 ${excess} 条，请优先用 delete_note 删减，直至笔记数量符合上限。`;
        }
        const result = await callLLM({
            model: config.chatModel,
            messages: [...messages, { role: "system", content: countPrompt }],
            temperature: 0.2,
            tools: noteTools.map((t) => t.definition),
        });
        if (typeof result === "string") {
            logger.warn("笔记维护请求失败，跳过本轮维护:", result);
            return;
        }
        const toolCalls = result.message.tool_calls ?? [];
        if (toolCalls.length === 0 && await getNoteCount() <= config.notesMaxCount) break;

        calls += toolCalls.length;
        // 并行执行，痕迹格式与主循环 recordToolCall 落盘后的线上格式一致
        const traces = await Promise.all(toolCalls.map(async (call) => ({
            role: "system",
            content: JSON.stringify({
                text: `调用了工具 ${call.function.name}，参数：${call.function.arguments}，结果：${await execNoteTool(call)}`,
            }),
        })));
        messages.push(...traces);

        if (round === NOTE_PASS_MAX_ROUNDS) {
            logger.warn("笔记维护达到轮数上限，强制结束:", agent.sessionId);
            const trimmed = await trimNotes(config.notesMaxCount);
            if (trimmed > 0) logger.warn(`已裁剪 ${trimmed} 条超额全局笔记`);
        }
    }
    logger.info(`笔记维护完成：${calls} 次工具调用`);
}
