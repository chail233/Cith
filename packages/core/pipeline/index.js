import logger from "../utils/logger.js";
import { buildContext } from "./context.ts";
import userCommands, { isBootstrapCommand } from "./handlers/user-commands.js";
import aiChat from "./handlers/ai-chat.js";
import proactiveChat from "./handlers/proactive-chat.js";
import {extractText} from "../utils/extractText.ts";

/** 处理器列表 */
const handlers = [
    userCommands,
    aiChat,
    proactiveChat,
];


export default async function runPipeline(ctxEvent) {
    //构建上下文
    const ctx = buildContext(ctxEvent);
    const text = extractText(ctx.message);
    if (!ctx.isTarget) {
        if (!(ctx.isAdmin && isBootstrapCommand(text))) {
            return;
        }
    }

    //如果已标记为处理完毕
    if (ctx.handled) return;

    //运行处理器，第一个返回 true 的停止后续处理器
    for (const handler of handlers) {
        try {
            const handled = await handler(ctx);
            if (handled === true) {
                logger.debug(`${ctx.space.channel} 消息已处理，${ctx.message.length} 段，处理器 ${handler.name}`);
                break;
            }
        }
        catch (err) {
            logger.error("处理器执行出错:", handler.name, err);
        }
    }
}
