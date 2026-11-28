import assert from "node:assert/strict";
import { mkdtemp, rmdir, unlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { decodeDesktopBinaryFrame } from "../packages/core/utils/desktop-frame.ts";
import { loadCoreDraft, toCorePatch } from "../packages/desktop/src/renderer/src/core-config.ts";
import { restoreSessions, snapshotOf } from "../packages/desktop/src/renderer/src/sessionSnapshot.ts";

test("桌面 Markdown 正文和本地附件随同一帧发送，也可只发附件", async (t) => {
    const dir = await mkdtemp(join(tmpdir(), "cith-desktop-markdown-"));
    const configPath = join(dir, "config.json");
    const attachments = [
        { type: "file", name: "报告.pdf", mime: "application/pdf", bytes: Buffer.from("%PDF") },
        { type: "image", name: "示例.png", mime: "image/png", bytes: Buffer.from([0x89, 0x50, 0x4e, 0x47]) },
        { type: "voice", name: "语音.mp3", mime: "audio/mpeg", bytes: Buffer.from("ID3") },
    ];
    process.env.CITH_CONFIG = configPath;
    t.after(async () => {
        await Promise.all(attachments.map(({ name }) => unlink(join(dir, name))));
        await unlink(configPath);
        await rmdir(dir);
    });
    await writeFile(configPath, "{}");
    await Promise.all(attachments.map(({ name, bytes }) => writeFile(join(dir, name), bytes)));
    const { default: config } = await import("../packages/core/config.js");
    const { default: DesktopAdapter } = await import("../packages/core/bot/adapters/DesktopAdapter.ts");
    const frames = [];
    const adapter = new DesktopAdapter(async () => {}, {
        readyState: WebSocket.OPEN,
        send: (data) => frames.push(Buffer.isBuffer(data) ? decodeDesktopBinaryFrame(data) : JSON.parse(data)),
    });
    const space = { from: "user", id: "desktop", channel: "desktop", conversationId: "对话" };
    const ctx = { adapter, space };
    const text = { type: "text", data: { text: "## 结果\n\n- 正文" } };
    const image = { type: "image", data: { media: { uri: "https://example.com/image.png" } } };
    const getSegments = (tool) => tool.definition.function.parameters.properties.segments;

    const normal = adapter.replyTool();
    assert.deepEqual(getSegments(normal).items.oneOf.map((item) => item.properties.type.enum[0]), [
        "text", "image", "file", "voice",
    ]);
    await normal.execute({ segments: [text, image] }, ctx);
    assert.deepEqual(frames[0].segments.map((segment) => segment.type), ["text", "image"]);
    assert.deepEqual(frames[0].segments[0], text);

    const initial = loadCoreDraft({});
    assert.equal(initial.desktopMarkdown, false);
    const { patch } = toCorePatch({ ...initial, desktopMarkdown: true }, initial);
    assert.deepEqual(patch, { desktopMarkdown: true });
    config.desktopMarkdown = patch.desktopMarkdown;

    const markdown = adapter.replyTool();
    const choices = getSegments(markdown).items.oneOf;
    assert.deepEqual(choices.map((item) => item.properties.type.enum[0]), ["text", "image", "file", "voice"]);
    assert.match(choices[0].description, /Markdown 正文/);
    assert.match(await markdown.execute({ segments: [text, image, text] }, ctx), /只接受一个/);
    assert.equal(frames.length, 1);

    const media = attachments.map(({ type, name }) => ({ type, data: { media: { localPath: join(dir, name) } } }));
    await markdown.execute({ segments: [text, ...media] }, ctx);
    assert.equal(frames.length, 2);
    const [body, ...received] = frames[1].segments;
    assert.deepEqual(body, { ...text, data: { ...text.data, format: "markdown" } });
    assert.deepEqual(received.map(({ type, data }) => ({ type, name: data.name, mime: data.mime, bytes: data.bytes })), attachments);

    await markdown.execute({ segments: [media[0]] }, ctx);
    assert.deepEqual(frames[2].segments, [received[0]]);
    await adapter.sendMsg(space, text.data.text);
    assert.deepEqual(frames[3].segments, [body]);
});

test("桌面历史恢复 Markdown 标记与旧版纯文本", () => {
    const segments = [
        { type: "text", data: { text: "**Markdown**", format: "markdown" } },
        { type: "text", data: { text: "旧版消息" } },
    ];
    const messages = [{ id: "消息", role: "agent", time: "", segments }];
    const snapshot = snapshotOf({
        conversations: [{ id: "对话", title: "对话", updated: "", messages }],
        archived: [],
        activeId: "对话",
    });
    assert.deepEqual(restoreSessions(snapshot).conversations[0].messages, messages);
});
