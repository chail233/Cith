import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { on, once } from "node:events";
import { copyFile, mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { setTimeout as delay } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { WebSocket } from "ws";

const core = fileURLToPath(new URL("../packages/core/", import.meta.url));
const text = (value) => ({ type: "text", data: { text: value } });
const call = (id, name, args) => ({
    id, type: "function", function: { name, arguments: JSON.stringify(args) },
});

async function listen(server) {
    server.listen(0, "127.0.0.1");
    await once(server, "listening");
    return server.address().port;
}

async function connect(url, token, child, signal) {
    while (child.exitCode === null && child.signalCode === null) {
        signal.throwIfAborted();
        const socket = new WebSocket(url, { headers: { Authorization: `Bearer ${token}` } });
        try {
            await once(socket, "open");
            return socket;
        } catch (error) {
            if (error.code !== "ECONNREFUSED") throw error;
            await delay(50, undefined, { signal });
        }
    }
    assert.fail("Core 启动时提前退出");
}

// 面板会广播日志，桌面通道也会推送工具事件，只取本次请求对应的帧。
async function exchange(socket, request, matches, signal) {
    const messages = on(socket, "message", { close: ["close"], signal });
    socket.send(JSON.stringify(request));
    for await (const [raw] of messages) {
        const frame = JSON.parse(raw.toString());
        if (matches(frame)) return frame;
    }
    assert.fail(`收到 ${request.action ?? request.type} 回应前连接已关闭`);
}

async function runCore(t, dir, config, check) {
    const path = join(dir, "config.json");
    const child = spawn(process.execPath, [join(core, "index.js")], {
        cwd: dir, windowsHide: true,
        env: { ...process.env, CITH_CONFIG: path, CITH_DATA: dir },
        stdio: ["ignore", "pipe", "pipe"],
    });
    const closed = once(child, "close");
    let log = "";
    for (const stream of [child.stdout, child.stderr]) {
        stream.setEncoding("utf8").on("data", chunk => { log = (log + chunk).slice(-4000); });
    }
    const signal = AbortSignal.any([t.signal, AbortSignal.timeout(15000)]);
    try {
        const api = await connect(`ws://127.0.0.1:${config.web.port}/api/v1/ws`, config.web.token, child, signal);
        const action = (name, params = {}) => exchange(api, { id: name, action: name, ...params },
            frame => frame.id === name, signal);
        assert.equal((await action("auth", { token: config.web.token })).data.authenticated, true);
        const desktop = await connect(`ws://127.0.0.1:${config.desktopPort}`, config.token, child, signal);
        await check(async (conversationId, content) => {
            const reply = await exchange(desktop, {
                type: "message", userId: "desktop", messageId: randomUUID(), conversationId,
                segments: [text(content)],
            }, frame => frame.type === "message", signal);
            assert.equal(reply.space.conversationId, conversationId);
            return reply.segments;
        });
        assert.equal((await action("shutdown")).data.stopping, true);
        if (child.exitCode === null && child.signalCode === null) await once(child, "exit", { signal });
        assert.equal(child.exitCode, 0);
    } catch (error) {
        t.diagnostic(log);
        throw error;
    } finally {
        if (child.exitCode === null && child.signalCode === null) child.kill("SIGKILL");
        await closed;
    }
}

test("Core 系统测试：桌面消息触发计划工具和回复，重启后按会话恢复计划", { timeout: 40000 }, async t => {
    const dir = await mkdtemp(join(tmpdir(), "cith-system-"));
    t.after(() => rm(dir, { recursive: true, force: true, maxRetries: 3 }));
    await mkdir(join(dir, "skills"));
    await mkdir(join(dir, "prompts"));
    await copyFile(join(core, "prompts/system.md"), join(dir, "prompts/system.md"));

    const requests = [];
    const llm = createServer(async (req, res) => {
        let body = "";
        for await (const chunk of req.setEncoding("utf8")) body += chunk;
        requests.push(JSON.parse(body));
        const calls = requests.length === 1
            ? [call("plan-1", "manage_plan", {
                goal: "安排出行", todos: [{ content: "预订车票", status: "pending" }],
            })]
            : [call("reply-1", "send_message", { segments: [text("计划已保存")] }), call("end-1", "finish_turn", {})];
        res.setHeader("Content-Type", "application/json");
        res.end(JSON.stringify({ choices: [{ index: 0, finish_reason: "tool_calls",
            message: { role: "assistant", content: null, tool_calls: calls } }] }));
    });
    t.after(() => llm[Symbol.asyncDispose]());
    const llmPort = await listen(llm);
    // 同时占住两个随机端口，避免桌面与面板被分配到同一端口。
    const desktop = createServer();
    const api = createServer();
    const config = {
        desktopPort: await listen(desktop), token: randomUUID(),
        web: { port: await listen(api), token: randomUUID() },
        targetUserId: ["desktop"], aiApiKey: "system-test",
        llmApiUrl: `http://127.0.0.1:${llmPort}/v1/chat/completions`,
        enableOnebot: false, enableWechat: false, enableLongTermMemory: false,
        enableSessionSnapshot: true, mcpServers: [{ name: "websearch", disabled: true }],
    };
    await Promise.all([desktop[Symbol.asyncDispose](), api[Symbol.asyncDispose]()]);
    await writeFile(join(dir, "config.json"), JSON.stringify(config));

    await runCore(t, dir, config, async send => {
        assert.deepEqual(await send("trip", "帮我制定出行计划"), [text("计划已保存")]);
        assert.equal(requests.length, 2);
        const user = requests[0].messages.find(message => message.role === "user");
        assert.match(user.content, /帮我制定出行计划/);
        const result = requests[1].messages.find(message => message.role === "tool" && message.tool_call_id === "plan-1");
        assert.match(result.content, /预订车票/);
    });
    await runCore(t, dir, config, async send => {
        assert.match((await send("trip", "#plan"))[0].data.text, /预订车票/);
        assert.deepEqual(await send("other", "#plan"), [text("当前没有任务计划")]);
        assert.equal(requests.length, 2, "查询计划命令不应调用模型");
    });
});
