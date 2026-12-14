import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

const supported = process.arch === "x64" && ["linux", "win32"].includes(process.platform);

test("Gomory 校验首次下载、复用、版本升级、损坏修复和离线回退", { skip: !supported }, async t => {
    const dir = await mkdtemp(join(tmpdir(), "cith-gomory-test-"));
    t.after(() => rm(dir, { recursive: true, force: true }));
    const name = process.platform === "win32" ? "gomory-windows-amd64.exe" : "gomory-linux-amd64";
    let tag = "v0.1.0-alpha.2";
    let payload = tag;
    let downloads = 0;
    let offline = false;
    mock.module("../packages/core/utils/logger.js", { defaultExport: { warn() {}, info() {} } });
    mock.module("undici", { namedExports: {
        Agent: class {},
        async fetch(url) {
            if (offline) throw new Error("离线");
            if (url.endsWith("/releases")) return Response.json([{
                tag_name: tag, published_at: "2026-12-14", draft: false, prerelease: true,
                assets: [{ name, digest: "sha256:" + createHash("sha256").update(tag).digest("hex") }],
            }]);
            assert.equal(url, `https://github.com/chail233/gomory/releases/download/${tag}/${name}`);
            downloads++;
            return new Response(payload);
        },
    } });
    const { prepareGomory } = await import("../packages/core/services/gomory-release.ts");
    const prepare = () => prepareGomory(dir, new AbortController().signal);

    payload = "损坏的下载";
    await assert.rejects(prepare(), /SHA-256/);
    payload = tag;
    const first = await prepare();
    await first.activate();
    assert.equal((await prepare()).path, first.path);
    assert.equal(downloads, 2);
    await writeFile(first.path, "损坏的本地文件");
    const repaired = await prepare();
    assert.equal(await readFile(repaired.path, "utf8"), tag);
    assert.equal(downloads, 3);
    await repaired.activate();

    tag = "v0.1.0-alpha.3";
    assert.equal((await prepare()).path, first.path);
    payload = tag;
    const next = await prepare();
    assert.equal(next.previous, first.path);
    offline = true;
    assert.equal((await prepare()).path, first.path);
    await next.activate();
    assert.equal((await prepare()).path, next.path);
    await rm(next.path);
    await assert.rejects(prepare(), /离线/);
});

test("长期记忆仅保留尚未接入的两个接口", async () => {
    const memory = await import("../packages/core/agent/long-term-memory.ts");
    assert.deepEqual(Object.keys(memory), ["addMemory", "searchMemory"]);
    await assert.rejects(memory.addMemory(), /尚未接入/);
    await assert.rejects(memory.searchMemory(), /尚未接入/);
});
