import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const configModule = new URL("../packages/core/config.js", import.meta.url).href;

function createConfigDir(t) {
    const dir = mkdtempSync(join(tmpdir(), "cith-config-test-"));
    t.after(() => rmSync(dir, { recursive: true, force: true }));
    return dir;
}

function loadConfig(file, body) {
    return spawnSync(process.execPath, ["--input-type=module", "-e", `
        import config, { ensureUserConfig } from ${JSON.stringify(configModule)};
        ${body}
    `], {
        env: { ...process.env, CITH_CONFIG: file },
        encoding: "utf8",
    });
}

test("Core 创建缺失的配置，写入 JSON 格式的默认值", (t) => {
    const file = join(createConfigDir(t), "profile", "config.json");
    const readOnly = loadConfig(file, "");
    assert.equal(readOnly.status, 0, readOnly.stderr);
    assert.equal(existsSync(file), false);

    const created = loadConfig(file, `
        if (!ensureUserConfig() || ensureUserConfig()) process.exit(2);
        if (config.mcpServers[0].command !== process.execPath) process.exit(3);
    `);
    assert.equal(created.status, 0, created.stderr);
    const saved = JSON.parse(readFileSync(file, "utf8"));
    assert.deepEqual(saved.members, {});
    assert.equal(saved.mcpServers[0].command, "$NODE");
    assert.equal(typeof saved.notesMaxCount, "number");
    assert.equal(typeof saved.web.path, "string");
});

test("Core 补全缺失字段，保留显式填写的值与注释", (t) => {
    const file = join(createConfigDir(t), "config.json");
    const original = {
        _comment: "保留的说明",
        enableOnebot: false,
        targetGroupId: [],
        guardApiKey: null,
        toolTimeout: 0,
        web: { port: 4321, token: "自定义值" },
        members: { "123": "成员" },
        mcpServers: [{ name: "websearch", disabled: true }],
    };
    writeFileSync(file, JSON.stringify(original));

    const updated = loadConfig(file, `
        if (config.members.get("123") !== "成员" || config.mcpServers.length !== 0) process.exit(2);
        if (!ensureUserConfig() || ensureUserConfig()) process.exit(3);
    `);
    assert.equal(updated.status, 0, updated.stderr);
    const saved = JSON.parse(readFileSync(file, "utf8"));
    const { web, ...fields } = original;
    for (const key of Object.keys(fields)) assert.deepEqual(saved[key], fields[key]);
    assert.equal(saved.web.port, web.port);
    assert.equal(saved.web.token, web.token);
    assert.equal(typeof saved.web.path, "string");
    assert.equal(typeof saved.chatModel, "string");
});

test("Core 遇到无法解析的配置时保留原文件并中止", (t) => {
    const file = join(createConfigDir(t), "config.json");
    const invalid = '{"web":';
    writeFileSync(file, invalid);

    const loaded = loadConfig(file, "ensureUserConfig();");

    assert.equal(loaded.status, 1);
    assert.match(loaded.stderr, /用户配置无法解析/);
    assert.equal(readFileSync(file, "utf8"), invalid);
});
