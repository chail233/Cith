import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { formatMemoryTime } from "../packages/core/utils/time.js";

const config = { enableLongTermMemory: true, toolTimeout: 0 };
const query = mock.fn();
let ready = true;
mock.module("../packages/core/config.js", { defaultExport: config });
mock.module("../packages/core/services/memory-store.ts", {
    namedExports: {
        getMemoryStore: () => ready ? "http://127.0.0.1:2333" : null,
        query,
        push: async () => assert.fail("查询不能写入记忆"),
    },
});
const { getAllTools, callTool } = await import("../packages/core/agent/tools.js");

function lookup(queries, signal) {
    return callTool({
        id: "memory-test",
        function: { name: "get_memory", arguments: JSON.stringify({ queries }) },
    }, { signal });
}

test("工具表提供结构化查询说明，五种有向查询一次提交", async () => {
    const tool = getAllTools().find(t => t.function.name === "get_memory").function;
    assert.deepEqual(tool.parameters.required, ["queries"]);
    assert.deepEqual(Object.keys(tool.parameters.properties.queries.items.properties), ["subject", "relation", "object"]);
    const first = { subject: "小林", relation: "喜欢", object: "咖啡", time: 1780000000, SourceMessageID: 1 };
    const second = { ...first, relation: "使用", object: "Go", time: 1780400000 };
    query.mock.mockImplementationOnce(async () => ({
        memories: [first, first, second],
        messages: [{ id: 1, content: "无关的私人对话" }],
    }));
    const signal = new AbortController().signal;
    const queries = [
        { subject: "小林" }, { object: "咖啡" },
        { subject: "小林", relation: "喜欢" }, { object: "咖啡", relation: "喜欢" },
        { subject: "小林", object: "Go" },
    ];
    const output = await lookup([{ subject: " 小林 " }, ...queries.slice(1)], signal);
    assert.deepEqual(query.mock.calls[0].arguments[0], queries);
    assert.equal(query.mock.calls[0].arguments[1], signal);
    assert.match(output, /小林 → 使用 → Go.*\n.*小林 → 喜欢 → 咖啡/);
    assert.ok(output.includes(formatMemoryTime(first.time * 1000)));
    assert.equal(output.match(/咖啡/g).length, 1);
    assert.doesNotMatch(output, /私人对话/);
});

test("查询格式错误时给模型纠正提示，不向服务发送残缺条件", async () => {
    query.mock.resetCalls();
    for (const input of [undefined, [], ["我喜欢什么"], [{}], [{ relation: "喜欢" }],
        [{ subject: "小林", relation: "喜欢", object: "咖啡" }], [{ subject: 42 }],
        [{ subject: "小林", typo: "咖啡" }], Array(6).fill({ object: "茶" })]) {
        assert.match(await lookup(input), /例如查小林/);
    }
    assert.equal(query.mock.callCount(), 0);
});

test("服务未就绪和查无结果时给出不同提示", async t => {
    t.after(() => { ready = true; });
    ready = false;
    assert.match(await lookup([{ subject: "小林" }]), /未就绪/);
    ready = true;
    query.mock.mockImplementationOnce(async () => ({ memories: [], messages: [] }));
    assert.match(await lookup([{ subject: "小林" }]), /别名/);
});
