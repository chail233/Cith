import { randomUUID } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, readFileSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

/** Core 和桌面主进程共用同一份文件约定，不依赖配置加载或服务启动。 */
const PERSONALITY_PROMPT_PATH = "prompts/personality.md";

export function readPersonalityPrompt(dataDir: string): string {
    try {
        return readFileSync(join(dataDir, PERSONALITY_PROMPT_PATH), "utf8");
    }
    catch (err) {
        if ((err as NodeJS.ErrnoException).code === "ENOENT") return "";
        throw err;
    }
}

/** 面板编辑器使用的文件快照，首次读取不创建文件。 */
export function getPersonalityPromptDoc(dataDir: string) {
    const text = readPersonalityPrompt(dataDir);
    const file = statSync(join(dataDir, PERSONALITY_PROMPT_PATH), { throwIfNoEntry: false });
    return {
        path: PERSONALITY_PROMPT_PATH,
        text,
        bytes: Buffer.byteLength(text, "utf8"),
        updatedAt: file?.mtime.toISOString() ?? null,
    };
}

export function savePersonalityPrompt(dataDir: string, raw: unknown): string {
    if (typeof raw !== "string") throw new Error("个性提示词必须是文本");
    const text = raw.replace(/^\uFEFF/, "").replace(/\r\n/g, "\n");
    const file = join(dataDir, PERSONALITY_PROMPT_PATH);
    if (!text && !existsSync(file)) return "";
    mkdirSync(dirname(file), { recursive: true });
    // 两个编辑器可能同时保存，各自写完独立临时文件再替换，保留上一版供恢复。
    const tmp = `${file}.${randomUUID()}.tmp`;
    try {
        writeFileSync(tmp, text, { encoding: "utf8", flag: "wx", mode: 0o600 });
        if (existsSync(file)) copyFileSync(file, `${file}.bak`);
        renameSync(tmp, file);
    }
    finally {
        rmSync(tmp, { force: true });
    }
    return text;
}
