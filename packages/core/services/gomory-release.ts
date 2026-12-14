import { createHash, randomUUID } from "node:crypto";
import { chmod, mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { getCACertificates } from "node:tls";
import { Agent, fetch } from "undici";
import logger from "../utils/logger.js";

const repository = "chail233/gomory";
const tagPattern = /^v\d+\.\d+\.\d+(?:-[\w.-]+)?$/;
const hashPattern = /^[a-f0-9]{64}$/;

interface Release {
    tag_name: string;
    draft: boolean;
    published_at: string;
    assets: { name: string; digest: string }[];
}

interface Version {
    tag: string;
    sha256: string;
}

function checksum(data: Buffer): string {
    return createHash("sha256").update(data).digest("hex");
}

let github: Agent | undefined;

async function request(url: string, signal: AbortSignal, timeout: number) {
    github ??= new Agent({ connect: { ca: [...getCACertificates("default"), ...getCACertificates("system")] } });
    const response = await fetch(url, {
        dispatcher: github,
        headers: { "User-Agent": "Cith-Core" },
        signal: AbortSignal.any([signal, AbortSignal.timeout(timeout)]),
    });
    if (!response.ok) throw new Error(`GitHub 请求失败 HTTP ${response.status}`);
    return response;
}

async function latest(asset: string, signal: AbortSignal): Promise<Version> {
    const response = await request(`https://api.github.com/repos/${repository}/releases`, signal, 10000);
    const releases = await response.json() as Release[];
    const release = releases.filter(r => !r.draft && r.published_at && tagPattern.test(r.tag_name))
        .sort((a, b) => b.published_at.localeCompare(a.published_at))[0];
    const digest = release?.assets.find(a => a.name === asset)?.digest;
    if (!digest?.startsWith("sha256:") || !hashPattern.test(digest.slice(7))) {
        throw new Error(`最新发布缺少 ${asset} 或有效 SHA-256`);
    }
    return { tag: release.tag_name, sha256: digest.slice(7) };
}

async function replace(path: string, content: Buffer | string) {
    const tmp = path + "." + randomUUID() + ".tmp";
    try {
        await writeFile(tmp, content, { mode: 0o700, flag: "wx" });
        await rename(tmp, path);
    } finally {
        await rm(tmp, { force: true });
    }
}

export async function prepareGomory(dir: string, signal: AbortSignal) {
    const asset = process.platform === "win32" ? "gomory-windows-amd64.exe" : "gomory-linux-amd64";
    if (process.arch !== "x64" || !["linux", "win32"].includes(process.platform)) {
        throw new Error(`Gomory 暂不支持 ${process.platform}/${process.arch}`);
    }
    await mkdir(dir, { recursive: true, mode: 0o700 });
    const manifest = join(dir, "version.json");
    const binary = (v: Version) => join(dir, v.sha256 + "-" + asset);
    let current: Version | undefined;
    try {
        const saved: Version = JSON.parse(await readFile(manifest, "utf8"));
        if (tagPattern.test(saved.tag) && hashPattern.test(saved.sha256)
            && checksum(await readFile(binary(saved))) === saved.sha256) current = saved;
    } catch (err) {
        if ((err as NodeJS.ErrnoException).code !== "ENOENT") logger.warn("Gomory 本地版本检查失败", err);
    }

    let next: Version;
    try {
        next = await latest(asset, signal);
        if (next.sha256 !== current?.sha256) {
            logger.info(`正在下载 Gomory ${next.tag}`);
            const url = `https://github.com/${repository}/releases/download/${next.tag}/${asset}`;
            const data = Buffer.from(await (await request(url, signal, 120000)).arrayBuffer());
            if (checksum(data) !== next.sha256) throw new Error("Gomory 下载文件 SHA-256 不匹配");
            await replace(binary(next), data);
        }
    } catch (err) {
        if (!current || signal.aborted) throw err;
        logger.warn(`Gomory 更新失败，沿用已校验的 ${current.tag}`, err);
        next = current;
    }
    if (process.platform === "linux") await chmod(binary(next), 0o700);
    const previous = current && current.sha256 !== next.sha256 ? binary(current) : undefined;
    return {
        path: binary(next),
        tag: next.tag,
        previous,
        async activate() {
            if (current?.tag === next.tag && !previous) return;
            await replace(manifest, JSON.stringify(next));
            if (previous) await rm(previous, { force: true });
        },
    };
}
