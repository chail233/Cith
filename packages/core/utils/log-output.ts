/** 日志按严重程度过滤，终端和面板共用同一份单行摘要。 */
const LEVELS = { DEBUG: 0, INFO: 1, WARN: 2, ERROR: 3 };
type Level = keyof typeof LEVELS;
type LogEntry = { level: Level; ts: number; msg: string };
const MAX_LENGTH = 240;

function summarize(value: unknown): string {
    // 禁止遍历对象或调用 toJSON，消息帧、循环引用和二进制内容都不展开。
    if (value instanceof Error) {
        // JSON.parse 会把输入片段拼入 SyntaxError，可能包含配置或会话原文。
        if (value instanceof SyntaxError) return value.name;
        const message = String(value.message).slice(0, MAX_LENGTH).split(/[\r\n]/, 1)[0];
        return `${value.name}: ${message}`;
    }
    if (ArrayBuffer.isView(value) || value instanceof ArrayBuffer) return `[二进制 ${value.byteLength} 字节]`;
    if (Array.isArray(value)) return `[数组 ${value.length} 项]`;
    if (value !== null && typeof value === "object") return "[对象]";
    if (typeof value === "function") return "[函数]";
    return String(value);
}

function format(args: unknown[]): string {
    let text = "";
    for (const arg of args) {
        if (text.length > MAX_LENGTH) break;
        try {
            text += (text ? " " : "") + summarize(arg).slice(0, MAX_LENGTH + 1);
        } catch {
            // 已撤销的代理或异常对象的属性访问也可能抛错。
            text += " [不可读]";
        }
    }
    const line = text
        .replace(/[\x00-\x1f\x7f\u2028\u2029]+/g, " ")
        .replace(/\bBearer\s+[^\s,;"]+/gi, "Bearer ***")
        .replace(/((?:token|api[_-]?key|password|secret)["']?\s*[:=]\s*["']?)[^\s,"'&}]+/gi, "$1***")
        .replace(/(?:data:[^\s,]*;base64,|base64:\/\/)[\w+/=-]*/gi, "[已省略媒体]")
        .trim();
    return line.length > MAX_LENGTH ? line.slice(0, MAX_LENGTH - 1) + "…" : line;
}

/** 配置加载阶段尚无事件总线，可只写终端。 */
export function createLogger(minLevel: unknown, emit?: (entry: LogEntry) => void) {
    const name = typeof minLevel === "string" ? minLevel.trim().toUpperCase() : "";
    const threshold = Object.hasOwn(LEVELS, name) ? LEVELS[name as Level] : LEVELS.INFO;
    let emitting = false;
    function writer(level: Level) {
        const enabled = LEVELS[level] >= threshold;
        return (...args: unknown[]) => {
            if (!enabled) return;
            const ts = Date.now();
            const msg = format(args);
            const line = `[${new Date(ts).toISOString()}] [${level}] ${msg}`;
            if (level === "ERROR") console.error(line);
            else if (level === "WARN") console.warn(line);
            else console.log(line);
            // 面板广播失败时仍在终端报告，但不能递归广播同一个故障。
            if (!emit || emitting) return;
            emitting = true;
            try { emit({ level, ts, msg }); }
            finally { emitting = false; }
        };
    }
    return { debug: writer("DEBUG"), info: writer("INFO"), warn: writer("WARN"), error: writer("ERROR") };
}
