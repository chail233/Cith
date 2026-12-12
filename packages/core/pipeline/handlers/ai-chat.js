import { getAgent } from "../../agent/AgentManager.ts";
import {nowTime} from "../../utils/time.js";


/**
 * @param {object} ctx
 * @returns {Promise<boolean>}
 */
export default async function aiChat(ctx) {
    const message = ctx.message || [];
    const selfMention = message.find((seg) => seg.type === "mention" && seg.data?.isSelf);
    if (ctx.space.from === "group" && !selfMention) return false;

    const msg = {
        role: "user",
        content: {
            name: ctx.senderName,
            id: ctx.userId,
            time: nowTime(),
            ...(ctx.messageId ? { messageId: ctx.messageId } : {}),
            ...(message.length ? { message } : {}),
        },
    };
    getAgent(ctx.space).memory.add(msg);

    await getAgent(ctx.space).run(ctx);

    return true;
}
