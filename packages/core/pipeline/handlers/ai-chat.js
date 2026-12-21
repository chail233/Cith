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
    const agent = getAgent(ctx.space);
    agent.memory.add(msg);
    if (agent.isRunning) {
        agent.pendingMessage = true;
    } else {
        await agent.run(ctx);
    }

    return true;
}
