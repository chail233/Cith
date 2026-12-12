import config from "../config.js";
import { publish } from "../api/event-bus.ts";
import { createLogger } from "./log-output.ts";

export const logger = createLogger(config.logLevel, (entry) => publish("log", entry));
export default logger;

/**
 * 微信扫码是本地交互提示，桌面端也按行识别它。独立于日志级别和长度限制，
 * 保留完整链接供扫码，不把登录链接写进面板事件缓冲。
 * @param {string | null} url 登录成功时传 null，通知桌面端清除二维码
 */
export function writeWechatLogin(url, relogin = false) {
    const prompt = url === null ? "WechatBot已登录！"
        : `WechatBot${relogin ? "重新登录" : ""}二维码: ${url.trim().split(/\s/, 1)[0]}`;
    process.stdout.write(`${prompt}\n`);
}
