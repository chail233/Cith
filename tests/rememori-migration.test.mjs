import assert from "node:assert/strict";
import { test, mock, after, afterEach } from "node:test";
import { mkdir, mkdtemp, readFile, readdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

const root = await mkdtemp(join(tmpdir(), "cith-migration-"));
process.env.CITH_DATA = root;
process.env.CITH_CONFIG = join(root, "config.json");
const legacy = "data/custom/old.mem";
await writeFile(process.env.CITH_CONFIG, JSON.stringify({ memoryStorePath: legacy }));
const { legacyMemoryStorePath } = await import("../packages/core/config.js");
const warn = mock.fn();
mock.module("../packages/core/utils/logger.js", { defaultExport: { warn, info() {} } });
mock.module("../packages/core/services/gomory.ts", {
    namedExports: {
        async startGomory(dir) {
            await mkdir(dir, { recursive: true });
            const { promise: closed, resolve: close } = Promise.withResolvers();
            return { baseUrl: "http://127.0.0.1:2333", closed, close };
        },
    },
});
const { initMemoryStore, closeMemoryStore } = await import("../packages/core/services/memory-store.ts");
const { migrateRememori } = await import("../packages/core/services/rememori-migration.ts");
afterEach(closeMemoryStore);
after(() => rm(root, { recursive: true, force: true }));

const ok = "Data pushed successfully";
const add = (id, text, createdAt) => JSON.stringify({ op: "add", id, text, createdAt, vector: "不应提交" });
const dir = join(root, "data/gomory");

test("启动时读取自定义路径，重放更新与删除，按时间分批，失败续传后只归档一次", async t => {
    assert.equal(legacyMemoryStorePath, legacy);
    await mkdir(join(root, "data/custom"), { recursive: true });
    const path = join(root, legacy);
    const raw = [
        add("a", "已覆盖", 1), add("b", "已删除", 2), '{"op":"del","id":"b"}',
        ...Array.from({ length: 20 }, (_, i) => add(String(i), `事实${20 - i}`, 20000 - i * 1000)),
        add("a", "最早记录", 0),
    ].join("\r\n");
    await writeFile(path, raw);
    const batches = [];
    t.mock.method(globalThis, "fetch", async (url, options) => {
        assert.equal(url, "http://127.0.0.1:2333/push");
        batches.push(options.body);
        return batches.length === 2 ? new Response("失败", { status: 500 }) : new Response(ok);
    });
    await initMemoryStore(legacyMemoryStorePath);
    assert.equal(await readFile(path, "utf8"), raw);
    assert.equal(batches.length, 2);
    assert.equal(batches[0].split("\n").length, 20);
    assert.match(batches[0], /^\[1970-01-01T00:00:00.000Z\] 最早记录\n.*事实1\n/);
    assert.doesNotMatch(batches.join(""), /已覆盖|已删除|不应提交/);
    assert.match(batches[1], /事实20$/);
    await closeMemoryStore();
    await initMemoryStore(legacyMemoryStorePath);
    assert.equal(batches[2], batches[1]);
    assert.deepEqual(warn.mock.calls.slice(1).map(call => call.arguments), []);
    assert.equal(await readFile(path + ".migrated", "utf8"), raw);
    await assert.rejects(readFile(path), { code: "ENOENT" });
    assert.deepEqual(await readdir(dir), []);
    await closeMemoryStore();
    await initMemoryStore(legacyMemoryStorePath);
    assert.equal(batches.length, 3);
    assert.equal(warn.mock.callCount(), 1);
});

test("格式异常不提交任何记录，异常回执不归档，已有备份不覆盖", async () => {
    await mkdir(dir, { recursive: true });
    const path = join(root, "test.mem");
    const raw = add("x", "事实", 5);
    const submit = mock.fn(async () => "未确认");
    const run = () => migrateRememori("test.mem", dir, submit, new AbortController().signal);
    await writeFile(path, raw + "\n{损坏");
    await assert.rejects(run(), /第 2 行格式错误/);
    assert.equal(submit.mock.callCount(), 0);
    await writeFile(path, raw);
    await assert.rejects(run(), /未确认/);
    assert.equal(await readFile(path, "utf8"), raw);
    await writeFile(path + ".migrated", "之前的备份");
    submit.mock.mockImplementation(async () => ok);
    await run();
    assert.equal(await readFile(path + ".migrated", "utf8"), "之前的备份");
    const archive = (await readdir(root)).find(name => name.startsWith("test.mem.migrated."));
    assert.equal(await readFile(join(root, archive), "utf8"), raw);
});

test("迁移只接受数据根内的 .mem，取消后不归档", async () => {
    const controller = new AbortController();
    const run = path => migrateRememori(path, dir, async () => ok, controller.signal);
    await assert.rejects(run("../outside.mem"), /路径无效/);
    await assert.rejects(run("config.json"), /路径无效/);
    const path = join(root, "abort.mem");
    await writeFile(path, add("a", "记录", 3));
    controller.abort();
    await assert.rejects(run("abort.mem"), { name: "AbortError" });
    assert.equal(await readFile(path, "utf8"), add("a", "记录", 3));
});
