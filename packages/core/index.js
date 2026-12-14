import logger from "./utils/logger.js";
import config, { ensureUserConfig, legacyMemoryStorePath } from "./config.js";
import { startOneBotServer } from "./bot/servers/OnebotServer.ts";
import runPipeline from "./pipeline/index.js";
import { extensionRegistry } from "./agent/extensions/registry.ts";
import { startApiServer } from "./api/server.ts";
import { setShutdownHandler } from "./api/actions/shutdown.ts";
import startWechatBotServer from "./bot/servers/WechatBotServer.ts";
import { startDesktopServer } from "./bot/servers/DesktopServer.ts";
import { startScheduler, stopScheduler } from "./services/scheduler.js";
import { wakeUp } from "./services/wake.js";
import { runPreflight } from "./services/preflight.ts";
import { initMemoryStore, closeMemoryStore } from "./services/memory-store.ts";
import { initSessionStore, flushSessionSaves } from "./agent/session-store.ts";

logger.info("SunbatwoBot 启动中...");

try {
    if (ensureUserConfig()) logger.info("已写入配置文件缺失的默认值");
}
catch (err) {
    logger.warn("无法写入配置默认值:", err);
}

runPreflight();

// 异步准备本地记忆服务
if (config.enableLongTermMemory) void initMemoryStore(legacyMemoryStorePath);

// 会话快照：加载上一进程遗留的各会话状态，供会话首次被使用时恢复
await initSessionStore();

// 扩展工具来源（MCP 等）：启动连接
await extensionRegistry.init();

if (config.enableOnebot) startOneBotServer(runPipeline);
else logger.debug("enableOnebot=false，跳过 QQ 接入服务");
if (config.enableWechat) startWechatBotServer(runPipeline);
else logger.debug("enableWechat=false，跳过微信接入");
startDesktopServer(runPipeline);

// 启动面板 API WebSocket 服务
const apiServer = startApiServer();

await startScheduler({ onFire: wakeUp });

const cleanup = async (signal) => {
    logger.info(`收到 ${signal} 信号，正在关闭...`);
    try { apiServer.close(); } catch { /* ignore */ }
    stopScheduler();
    await flushSessionSaves();
    await closeMemoryStore();
    await extensionRegistry.shutdown();
    process.exit(0);
};

// 优雅退出钩子：shutdown action（桌面客户端停止内置 core）复用同一条清理链
setShutdownHandler(() => cleanup("shutdown"));
process.on('SIGINT', () => cleanup('SIGINT'));
process.on('SIGTERM', () => cleanup('SIGTERM'));
process.on('uncaughtException', async (err) => {
    logger.error('未捕获的异常:', err);
    await flushSessionSaves();
    await closeMemoryStore();
    await extensionRegistry.shutdown();
    process.exit(1);
});
