import { test, after } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createLogger } from "../packages/core/utils/log-output.ts";

// 用临时配置覆盖最低级别，避免依赖开发机的配置和凭据。
const dir = mkdtempSync(join(tmpdir(), "cith-logger-"));
after(() => rmSync(dir, { recursive: true, force: true }));
process.env.CITH_CONFIG = join(dir, "config.json");
writeFileSync(process.env.CITH_CONFIG, JSON.stringify({
    logLevel: "debug", token: "abc123", web: { token: "xyz123" },
    aiApiKey: "your_test_key", llmApiUrl: "http://127.0.0.1:1/v1",
}));
const { default: logger, writeWechatLogin } = await import("../packages/core/utils/logger.js");
const { eventLog } = await import("../packages/core/api/event-log.ts");
const { runPreflight } = await import("../packages/core/services/preflight.ts");
const { buildReplyTool } = await import("../packages/core/bot/adapters/reply-tool.ts");
const { textCap } = await import("../packages/core/bot/adapters/reply-segment-caps.ts");
const { onToolEnd } = await import("../packages/core/agent/tool-hooks.ts");

function capture(t) {
    eventLog.clear();
    const lines = [];
    for (const stream of ["log", "warn", "error"]) {
        t.mock.method(console, stream, (...args) => lines.push([stream, ...args]));
    }
    return lines;
}

test("最低级别过滤同时作用于终端和事件，无效配置回退 INFO", (t) => {
    const lines = capture(t);
    for (const [level, expected] of [
        [undefined, ["INFO", "WARN", "ERROR"]],
        ["无效", ["INFO", "WARN", "ERROR"]],
        [" warn ", ["WARN", "ERROR"]],
        ["ERROR", ["ERROR"]],
    ]) {
        const entries = [];
        const log = createLogger(level, entry => entries.push(entry.level));
        for (const name of ["debug", "info", "warn", "error"]) log[name](name);
        assert.deepEqual(entries, expected);
        assert.equal(lines.length, expected.length);
        lines.length = 0;
    }
});

test("终端与面板共用有界单行摘要，不展开对象、二进制、凭据和堆栈", (t) => {
    const lines = capture(t);
    const raw = { text: "私密正文", toJSON: () => assert.fail("不应序列化对象") };
    raw.self = raw;
    logger.debug("事件", raw, [raw], Buffer.from("私密正文"));
    logger.info("换行\r\n第二行", "字".repeat(10000));
    logger.warn("token=abc123 Authorization: Bearer xyz123", "data:image/png;base64,QUJD");
    logger.error("请求失败", new Error("网络超时\n私密正文"), new SyntaxError("私密正文"));
    const entries = eventLog.toArray().map(frame => frame.data);
    assert.deepEqual(entries.map(e => e.level), ["DEBUG", "INFO", "WARN", "ERROR"]);
    assert.deepEqual(lines.map(([stream]) => stream), ["log", "log", "warn", "error"]);
    for (const [i, { level, ts, msg }] of entries.entries()) {
        assert.deepEqual(lines[i].slice(1), [`[${new Date(ts).toISOString()}] [${level}] ${msg}`]);
        assert.doesNotMatch(msg, /[\r\n]|私密正文|abc123|xyz123|QUJD|at TestContext/);
        assert.ok(msg.length <= 240);
    }
    assert.match(entries[1].msg, /…$/);
    assert.match(entries[3].msg, /网络超时/);
});

test("配置自检保留错误和警告各自的级别，不显示短令牌", (t) => {
    capture(t);
    const issues = runPreflight();
    const frames = eventLog.toArray();
    assert.ok(issues.some(issue => issue.level === "error"));
    assert.ok(issues.some(issue => issue.level === "warn"));
    assert.deepEqual(frames.map(e => e.data.level), issues.map(i => i.level.toUpperCase()));
    assert.doesNotMatch(JSON.stringify([issues, frames]), /abc123|xyz123/);
});

test("OneBot 心跳和原始消息不输出，错误帧只报告一次警告", async (t) => {
    const { OnebotServer } = await import("../packages/core/bot/servers/OnebotServer.ts");
    capture(t);
    const received = [];
    const server = new OnebotServer(async () => {});
    server.adapter = { onMessage: ctx => received.push(ctx.message) };
    const message = [{ type: "text", data: { text: "私密正文" } }];
    await server.onRawMessage(JSON.stringify({ post_type: "meta_event", meta_event_type: "heartbeat" }));
    await server.onRawMessage(JSON.stringify({ post_type: "message", message }));
    assert.deepEqual(received, [message]);
    assert.equal(eventLog.size(), 0);
    await server.onRawMessage("私密正文");
    assert.deepEqual(eventLog.toArray().map(frame => frame.data.level), ["WARN"]);
    assert.doesNotMatch(JSON.stringify(eventLog.toArray()), /私密正文/);
});

test("模型的错误响应不进入日志，可回退的请求只记警告", async (t) => {
    capture(t);
    t.mock.method(globalThis, "fetch", async () => Response.json({
        error: { message: "私密响应" },
    }, { status: 400 }));
    const { callLLM } = await import("../packages/core/agent/client.ts");
    const request = { model: "test-model", messages: [{ role: "user", content: "私密请求" }] };
    await callLLM(request);
    await callLLM({ ...request, maintenance: "笔记维护" });
    const frames = eventLog.toArray();
    assert.deepEqual(frames.map(frame => frame.data.level), ["ERROR", "WARN"]);
    assert.match(frames[0].data.msg, /HTTP 400/);
    assert.doesNotMatch(JSON.stringify(frames), /私密/);
});

test("发言成功、部分失败和全部失败分别记录 DEBUG、WARN 和 ERROR，回执仍保留细节", async (t) => {
    capture(t);
    const tool = buildReplyTool([textCap()]);
    const segments = [{ type: "text", data: { text: "私密正文" } }];
    for (const failures of [[], ["私密原因"], ["私密原因", "私密原因"]]) {
        const adapter = { channel: "wechat", sendReply: async () => ({ attempts: 2, failures }) };
        const result = await tool.execute({ segments }, { adapter });
        if (failures.length) assert.match(result.receipt ?? result, /私密原因/);
    }
    const frames = eventLog.toArray();
    assert.deepEqual(frames.map(e => e.data.level), ["DEBUG", "WARN", "ERROR"]);
    assert.doesNotMatch(JSON.stringify(frames), /私密/);
});

test("工具超时记为警告，结束标记静默，桌面端仍能收到完整结果", (t) => {
    capture(t);
    const events = [];
    const ctx = { adapter: { sendToolEvent: (_, event) => events.push(event) } };
    const start = { toolName: "get_memory", startedAt: Date.now() };
    onToolEnd(ctx, start, "returned", "私密结果");
    onToolEnd(ctx, start, "timeout", "私密结果");
    onToolEnd(ctx, { ...start, toolName: "finish_turn" }, "returned", "结束");
    assert.equal(events[0].output, "私密结果");
    const frames = eventLog.toArray();
    assert.deepEqual(frames.map(e => e.data.level), ["DEBUG", "WARN"]);
    assert.doesNotMatch(JSON.stringify(frames), /私密结果|finish_turn/);
});

test("微信扫码提示保留桌面端识别格式和完整链接，不进入面板缓冲", (t) => {
    eventLog.clear();
    const url = "https://example.test/" + "a".repeat(300);
    const write = t.mock.method(process.stdout, "write", () => true);
    writeWechatLogin(url);
    writeWechatLogin(url, true);
    writeWechatLogin(null);
    write.mock.restore();
    assert.deepEqual(write.mock.calls.map(c => c.arguments[0]), [
        `WechatBot二维码: ${url}\n`, `WechatBot重新登录二维码: ${url}\n`, "WechatBot已登录！\n",
    ]);
    assert.equal(eventLog.size(), 0);
});
