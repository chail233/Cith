import type { ToolModule } from "../types.ts";

export const FINISH_TURN_TOOL_NAME = "finish_turn";

const finishTurnTool: ToolModule = {
    definition: {
        type: "function",
        function: {
            name: FINISH_TURN_TOOL_NAME,
            description: "本批执行后结束对话轮次。与最终发言同批调用，沉默时单独调用。还需查看工具结果或继续工作时不要调用。",
            parameters: { type: "object", properties: {}, additionalProperties: false },
        },
    },
    async execute() {
        return "已请求在当前工具批次处理完毕后结束循环";
    },
};

export default finishTurnTool;
