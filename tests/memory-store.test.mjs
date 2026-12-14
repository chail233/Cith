import { test, mock, afterEach } from "node:test";
import assert from "node:assert/strict";

const baseUrl = "http://127.0.0.1:2333";
const config = { enableLongTermMemory: true };
mock.module("../packages/core/config.js", { defaultExport: config });
const warn = mock.fn();
mock.module("../packages/core/utils/logger.js", { defaultExport: { warn } });
mock.module("../packages/core/services/gomory.ts", {
    namedExports: {
        async startGomory() {
            const { promise: closed, resolve: close } = Promise.withResolvers();
            return { baseUrl, closed, close };
        },
    },
});
const { push, query, initMemoryStore, closeMemoryStore } = await import("../packages/core/services/memory-store.ts");
const { addMemory, searchMemory } = await import("../packages/core/agent/long-term-memory.ts");
afterEach(closeMemoryStore);

test("addMemory 原样传递历史文本，保留所有角色、空格和换行", async t => {
    await initMemoryStore();
    const history = '  {"role":"system","content":"提示"}\n{"role":"tool","content":"回执"}\n';
    const request = t.mock.method(globalThis, "fetch", async (_, { body }) => {
        assert.equal(body, history);
        return new Response("Data pushed successfully");
    });
    assert.equal(await addMemory(history), true);
    assert.equal(request.mock.callCount(), 1);
});

test("长期记忆查询合并重复命中，保留关联原文和不同来源", async t => {
    await initMemoryStore();
    const queries = [{ subject: "小林" }, { object: "咖啡" }];
    const first = { subject: "小林", relation: "喜欢", object: "咖啡", SourceMessageID: 1, time: 100 };
    const second = { ...first, SourceMessageID: 2 };
    const messages = [{ id: 1, content: "喜欢咖啡" }, { id: 2, content: "我爱咖啡" }];
    t.mock.method(globalThis, "fetch", async (_, { body }) => {
        assert.deepEqual(JSON.parse(body), queries);
        return Response.json({ memories: [first, first, second], messages });
    });
    assert.deepEqual(await searchMemory(queries), { memories: [first, second], messages });
});

test("长期记忆捕获并记录服务错误，空查询和禁用时静默跳过", async t => {
    const empty = { memories: [], messages: [] };
    warn.mock.resetCalls();
    assert.equal(await addMemory(" "), false);
    assert.deepEqual(await searchMemory([]), empty);
    assert.equal(await addMemory("测试"), false);
    assert.deepEqual(await searchMemory([{ subject: "小林" }]), empty);
    assert.match(warn.mock.calls[0].arguments[1].message, /不能为空/);
    assert.match(warn.mock.calls[1].arguments[1].message, /未就绪/);
    assert.match(warn.mock.calls[2].arguments[1].message, /未就绪/);
    config.enableLongTermMemory = false;
    t.after(() => { config.enableLongTermMemory = true; });
    assert.equal(await addMemory("测试"), false);
    assert.deepEqual(await searchMemory([{ subject: "小林" }]), empty);
    assert.equal(warn.mock.callCount(), 3);
});

test("push 直接发送原文，服务未就绪或输入为空时不发请求", async t => {
    const history = " 小林：我喜欢咖啡。\n助手：记住了。\n";
    const request = t.mock.method(globalThis, "fetch", async (url, options) => {
        assert.equal(url, baseUrl + "/push");
        assert.equal(options.method, "POST");
        assert.match(options.headers["Content-Type"], /^text\/plain/);
        assert.equal(options.body, history);
        return new Response("Data pushed successfully");
    });
    await assert.rejects(push(history), /未就绪/);
    await initMemoryStore();
    await assert.rejects(push("  \n"), /不能为空/);
    assert.equal(await push(history), "Data pushed successfully");
    assert.equal(request.mock.callCount(), 1);
});

test("query 批量提交条件，保留来源 ID、秒时间戳和原文", async t => {
    await initMemoryStore();
    const queries = [{ subject: "小林", relation: "喜欢" }, { object: "咖啡" }];
    const result = {
        memories: [{ subject: "小林", relation: "喜欢", object: "咖啡", SourceMessageID: 4, time: 1780000000 }],
        messages: [{ id: 4, content: "小林喜欢咖啡。" }],
    };
    t.mock.method(globalThis, "fetch", async (url, options) => {
        assert.equal(url, baseUrl + "/query");
        assert.equal(options.method, "POST");
        assert.equal(options.headers["Content-Type"], "application/json");
        assert.deepEqual(JSON.parse(options.body), queries);
        return Response.json(result);
    });
    assert.deepEqual(await query(queries), result);
});

test("区分空结果、HTTP 失败与协议错误，不把响应原文带入异常", async t => {
    await initMemoryStore();
    const empty = { memories: [], messages: [] };
    const responses = [
        Response.json(empty), new Response("隐私", { status: 500 }),
        new Response("隐私"), Response.json({ memories: [{}], messages: [] }),
    ];
    t.mock.method(globalThis, "fetch", async () => responses.shift());
    assert.deepEqual(await query([]), empty);
    await assert.rejects(push("测试"), err => /HTTP 500/.test(err.message) && !err.message.includes("隐私"));
    await assert.rejects(query([]), /响应格式异常/);
    await assert.rejects(query([]), /响应格式异常/);
});

test("调用方取消或服务关闭时中断在途请求", async t => {
    await initMemoryStore();
    t.mock.method(globalThis, "fetch", (_, { signal }) => new Promise((_, reject) => {
        signal.addEventListener("abort", () => reject(signal.reason), { once: true });
    }));
    const controller = new AbortController();
    const read = assert.rejects(query([], controller.signal), { name: "AbortError" });
    controller.abort();
    await read;
    const write = assert.rejects(push("测试"), { name: "AbortError" });
    await closeMemoryStore();
    await write;
    await assert.rejects(query([]), /未就绪/);
});
