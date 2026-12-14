import { searchMemory } from "../long-term-memory.ts";
import { getMemoryStore } from "../../services/memory-store.ts";
import { formatMemoryTime } from "../../utils/time.js";
import type { MemoryQuery } from "../../services/memory-store.ts";
import type { ToolContext, ToolDefinition, ToolModule } from "../types.ts";

const MAX_QUERIES = 5;
const MAX_RESULT_CHARS = 6000;
const GUIDE = '例如查小林喜欢什么用 {"subject":"小林","relation":"喜欢"}，' +
    '查谁喜欢咖啡用 {"relation":"喜欢","object":"咖啡"}。';

export interface GetMemoryParams {
    queries?: unknown;
}

export const definition: ToolDefinition = {
    type: "function",
    function: {
        name: "get_memory",
        description: "按「主语 → 关系 → 宾语」查询长期记忆。实体用具体名称或别名，勿填整句问题。" +
            "只填主语查它与谁或什么有关，只填宾语反查关联的主语。两者都填查从主语到宾语的关系。" +
            GUIDE + "不确定关系词时先省略，查到实体后可沿关系继续查。",
        parameters: {
            type: "object",
            properties: {
                queries: {
                    type: "array", minItems: 1, maxItems: MAX_QUERIES,
                    description: "各条件独立查询，合并结果。每项至少填主语或宾语，最多填两个字段。",
                    items: {
                        type: "object",
                        properties: {
                            subject: { type: "string", description: "主语，如小林" },
                            relation: { type: "string", description: "精确关系词，如喜欢、使用、居住于、任职于" },
                            object: { type: "string", description: "宾语，如咖啡" },
                        },
                        additionalProperties: false,
                    },
                },
            },
            required: ["queries"],
            additionalProperties: false,
        },
    },
};

function parseQuery(value: unknown): MemoryQuery | null {
    if (!value || typeof value !== "object" || Array.isArray(value)) return null;
    const fields = value as Record<string, unknown>;
    for (const [key, field] of Object.entries(fields)) {
        if (!["subject", "relation", "object"].includes(key) || typeof field !== "string") return null;
    }
    const subject = String(fields.subject ?? "").trim();
    const relation = String(fields.relation ?? "").trim();
    const object = String(fields.object ?? "").trim();
    if (subject && object) return relation ? null : { subject, object };
    if (subject) return relation ? { subject, relation } : { subject };
    if (object) return relation ? { object, relation } : { object };
    return null;
}

export async function execute(param: GetMemoryParams, ctx?: ToolContext): Promise<string> {
    const input = param?.queries;
    if (!Array.isArray(input) || !input.length || input.length > MAX_QUERIES) {
        return `queries 必须是含 1 到 ${MAX_QUERIES} 个查询对象的数组。${GUIDE}`;
    }
    const queries: MemoryQuery[] = [];
    for (const [i, item] of input.entries()) {
        const condition = parseQuery(item);
        if (!condition) {
            return `第 ${i + 1} 项无效。至少填 subject 或 object，不能三项全填，字段值须为字符串。${GUIDE}`;
        }
        queries.push(condition);
    }
    if (!getMemoryStore()) return "长期记忆服务未就绪，暂时无法查询。";
    const { memories } = await searchMemory(queries, ctx?.signal);
    if (!memories.length) {
        return "未取得相关记忆。可去掉关系词、换用已知别名，或分别用主语和宾语查两个方向。";
    }

    // 同一篇概要可能涉及多个人，只返回命中的关系，避免带入无关对话。
    let output = "以下为历史记忆，括号内为关系更新时间。";
    for (const [index, memory] of memories.sort((a, b) => b.time - a.time).entries()) {
        const date = formatMemoryTime(memory.time * 1000);
        const line = `\n- ${memory.subject} → ${memory.relation} → ${memory.object}（${date || "时间未知"}）`;
        if (output.length + line.length > MAX_RESULT_CHARS) {
            output += `\n另有 ${memories.length - index} 条未展示，请缩小查询范围。`;
            break;
        }
        output += line;
    }
    return output;
}

export default { definition, execute } satisfies ToolModule<GetMemoryParams>;
