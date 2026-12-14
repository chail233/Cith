import { test, mock, beforeEach } from "node:test";
import assert from "node:assert/strict";

const config = { enableLongTermMemory: true };
const addMemory = mock.fn(async () => true);
let summary;
mock.module("../packages/core/config.js", { defaultExport: config });
mock.module("../packages/core/utils/logger.js", { defaultExport: { debug() {} } });
mock.module("../packages/core/agent/client.ts", {
    namedExports: { callLLM: async () => ({ message: { content: summary } }) },
});
mock.module("../packages/core/agent/long-term-memory.ts", { namedExports: { addMemory } });
const { ChatRecorder } = await import("../packages/core/agent/recorder.js");

beforeEach(() => {
    config.enableLongTermMemory = true;
    addMemory.mock.resetCalls();
    summary = "- 新事实";
});

function recorder(midSummary = "") {
    const memory = new ChatRecorder();
    memory.restore({ midSummary, messages: [{ role: "assistant", content: "原对话" }] });
    return memory;
}

test("首次摘要不写长期记忆，后续更新只提交完整的上一版字符串", async () => {
    const memory = recorder();
    summary = "- 事实一\n- 事实二";
    await memory.compress();
    assert.equal(addMemory.mock.callCount(), 0);
    memory.add({ role: "assistant", content: "新对话" });
    summary = "- 事实三";
    await memory.compress();
    assert.deepEqual(addMemory.mock.calls.map(c => c.arguments), [["事实一\n事实二"]]);
    assert.equal(memory.getMidSummary(), "事实一\n事实二\n事实三");
});

test("没有新事实、概要未变化或关闭长期记忆时不提交", async () => {
    const memory = recorder("旧事实");
    summary = "无";
    await memory.compress();
    assert.equal(memory.length, 1);
    summary = "- 旧事实";
    await memory.compress();
    assert.equal(memory.length, 0);
    config.enableLongTermMemory = false;
    memory.add({ role: "assistant", content: "新对话" });
    summary = "- 新事实";
    await memory.compress();
    assert.equal(memory.getMidSummary(), "旧事实\n新事实");
    assert.equal(addMemory.mock.callCount(), 0);
});

test("写入失败保留原始快照，重试时不改写旧概要格式", async () => {
    const previous = " 旧事实一\r\n旧事实二 ";
    const memory = recorder(previous);
    const before = memory.snapshot();
    addMemory.mock.mockImplementationOnce(async () => false);
    await memory.compress();
    assert.deepEqual(memory.snapshot(), before);
    await memory.compress();
    assert.deepEqual(addMemory.mock.calls.map(c => c.arguments), [[previous], [previous]]);
    assert.equal(memory.length, 0);
});

test("写入期间清空会话，不恢复过期概要或删除新消息", async () => {
    const memory = recorder("旧事实");
    addMemory.mock.mockImplementationOnce(async () => {
        memory.clear();
        memory.add({ role: "assistant", content: "清空后的消息" });
        return true;
    });
    await memory.compress();
    assert.equal(memory.getMidSummary(), "");
    assert.equal(memory.length, 1);
});
