import assert from "node:assert/strict";
import { test } from "node:test";
import { resolveGomorySettings } from "../packages/core/services/gomory.ts";
import { gomoryPreview, loadCoreDraft, toCorePatch } from "../packages/desktop/src/renderer/src/core-config.ts";

const chat = {
    llmApiUrl: "https://chat.example/v1/chat/completions",
    aiApiKey: "chat-key",
    chatModel: "chat-model",
};

test("Gomory 可独立设置基础地址或完整端点，模型名沿用聊天配置", () => {
    for (const url of ["http://localhost:8000/v1", "https://memory.example/api/v1"]) {
        for (const suffix of ["", "/chat/completions", "/chat/completions/"]) {
            const settings = resolveGomorySettings({
                ...chat, gomoryApiUrl: ` ${url}${suffix} `, gomoryApiKey: " memory-key ",
            });
            assert.deepEqual(settings, { base_url: url, api_key: "memory-key", model: chat.chatModel });
        }
    }
});

test("Gomory 地址或密钥缺失、无效时整组回退，避免跨端点混用密钥", () => {
    const fallback = { base_url: "https://chat.example/v1", api_key: chat.aiApiKey, model: chat.chatModel };
    assert.deepEqual(resolveGomorySettings(chat), fallback);
    for (const gomoryApiUrl of [null, 42, "", " ", "错误地址", "ftp://example.com", "https://", "https://user:pass@example.com"]) {
        assert.deepEqual(resolveGomorySettings({ ...chat, gomoryApiUrl, gomoryApiKey: "memory-key" }), fallback);
    }
    for (const gomoryApiKey of [undefined, null, false, "", " ", "your_api_key", "***", "a\nb"]) {
        assert.deepEqual(resolveGomorySettings({ ...chat, gomoryApiUrl: "https://memory.example/v1", gomoryApiKey }), fallback);
    }
});

test("桌面配置只保存修改过的 Gomory 字段，支持清空以恢复默认配置", () => {
    const initial = loadCoreDraft(chat);
    const settings = { gomoryModel: "memory-model", gomoryApiUrl: "https://memory.example/v1", gomoryApiKey: "memory-key" };
    const draft = loadCoreDraft({ ...chat, ...settings });
    assert.deepEqual(toCorePatch(draft, initial), { patch: settings });
    assert.deepEqual(toCorePatch(initial, draft), { patch: { gomoryApiUrl: "", gomoryApiKey: "", gomoryModel: "" } });
});

test("桌面预览与核心的地址、密钥回退选择一致，提示不包含密钥", () => {
    for (const [url, key, mode] of [
        ["", "", "chat"],
        ["https://memory.example/v1", "", "incomplete"],
        ["", "memory-key", "incomplete"],
        ["ftp://example.com", "memory-key", "invalidUrl"],
        ["https://memory.example/v1", "your_key", "invalidKey"],
        ["https://memory.example/v1", "memory-key", "custom"],
    ]) {
        const cfg = { ...chat, gomoryModel: " memory-model ", gomoryApiUrl: url, gomoryApiKey: key };
        const preview = gomoryPreview(loadCoreDraft(cfg));
        assert.equal(preview.mode, mode);
        assert.equal(preview.model, "memory-model");
        assert.equal(resolveGomorySettings(cfg).model, preview.model);
        assert.equal(preview.warning, mode !== "chat" && mode !== "custom");
        assert.equal(resolveGomorySettings(cfg).api_key, mode === "custom" ? key : chat.aiApiKey);
        assert.doesNotMatch(preview.hint, /memory-key|chat-key|your_key/);
    }
});
