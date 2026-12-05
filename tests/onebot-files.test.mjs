import { test } from "node:test";
import assert from "node:assert/strict";
import { tmpdir } from "node:os";
import { join } from "node:path";
import OnebotAdapter from "../packages/core/bot/adapters/OnebotAdapter.ts";
import { OnebotServer } from "../packages/core/bot/servers/OnebotServer.ts";

function mockOnebot(response) {
    const events = [];
    const actions = [];
    const pipeline = async (event) => { events.push(event); };
    const server = new OnebotServer(pipeline);
    const socket = {
        readyState: 1,
        send(payload) {
            const { action, params, echo } = JSON.parse(payload);
            actions.push({ action, params });
            queueMicrotask(() => server.onRawMessage(JSON.stringify({ ...response, echo })));
        },
    };
    server.socket = socket;
    server.adapter = new OnebotAdapter(pipeline, socket);
    return {
        actions,
        events,
        receive: (message_type, data) => server.onRawMessage(JSON.stringify({
            post_type: "message",
            message_type,
            message_id: events.length + 1,
            user_id: 123,
            group_id: 456,
            message: [{ type: "file", data }],
        })),
    };
}

test("OneBot 文件：群聊和私聊用文件 ID 取路径并交给管道", async () => {
    const path = join(tmpdir(), "napcat", "downloaded.pdf");
    const { actions, events, receive } = mockOnebot({
        status: "ok",
        data: { file: path, file_name: "报告.pdf", url: path },
    });

    await receive("group", { file: "报告.pdf", file_id: "group-file", path: "" });
    await receive("private", { file: "报告.pdf", file_id: "private-file" });

    assert.deepEqual(actions, [
        { action: "get_file", params: { file_id: "group-file" } },
        { action: "get_file", params: { file_id: "private-file" } },
    ]);
    assert.deepEqual(events.map(({ space }) => space.from), ["group", "user"]);
    const file = { type: "file", data: { media: { uri: "", localPath: path }, name: "报告.pdf" } };
    assert.deepEqual(events.map(({ message }) => message), [[file], [file]]);
});

test("OneBot 文件：事件里已有本地路径时直接复用", async () => {
    const path = join(tmpdir(), "napcat", "report.txt");
    const { actions, events, receive } = mockOnebot();

    await receive("private", { file: "report.txt", file_id: "file-id", path });

    assert.deepEqual(actions, []);
    assert.deepEqual(events[0].message, [
        { type: "file", data: { media: { uri: "", localPath: path }, name: "report.txt" } },
    ]);
});

test("OneBot 文件：获取路径失败时保留文件名和已有链接", async () => {
    const { events, receive } = mockOnebot({ status: "failed", retcode: 100 });
    const url = "https://example.com/report.txt";

    await receive("group", { file: "report.txt", file_id: "file-id", url });

    assert.deepEqual(events[0].message, [
        { type: "file", data: { media: { uri: url }, name: "report.txt" } },
    ]);
});
