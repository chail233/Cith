/** 供核心与桌面配置预览共用，只检查格式，不请求模型服务。 */
export function gomoryEndpointMode(address: unknown, apiKey: unknown) {
    const url = typeof address === "string" ? address.trim() : "";
    const key = typeof apiKey === "string" ? apiKey.trim() : "";
    if (!url && !key) return "chat";
    if (!url || !key) return "incomplete";
    const endpoint = /^https?:\/\/[^/\s\\][^\s\\]*$/i.test(url) ? URL.parse(url) : null;
    if (!endpoint || endpoint.username || endpoint.password) return "invalidUrl";
    if (/^your_/i.test(key) || /\s/.test(key) || key === "***") return "invalidKey";
    return "custom";
}
