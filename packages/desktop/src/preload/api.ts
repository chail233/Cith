import { ipcRenderer, type IpcRendererEvent } from 'electron'
import type { UiSettings } from '../shared/settings.ts'
import type { PersistedSessions } from '../shared/session.ts'
import type { CoreConfig, CoreLogLine, CoreSetupState, CoreStatus } from '../shared/core-types.ts'
import type { DesktopUpdateState } from '../shared/update.ts'

/** 消息通道连接状态（主进程 → 渲染层广播） */
export type BackendStatus = {
    state: 'idle' | 'connecting' | 'connected' | 'reconnecting'
    /** 最近一次失败的原因（重连中或地址无效时显示） */
    message?: string
}

/** 消息通道连接配置 */
export type BackendConfig = { url: string; token: string }

/** 选取的本地文件：内容以原始字节返回，kind 标记所用的选择对话框 */
export type PickedFile = {
    kind: 'image' | 'file'
    name: string
    path: string
    mime: string
    size: number
    bytes: ArrayBuffer
}

/** 占位协议帧段：统一段直传，正式协议定型后替换 */
export type FrameSegment = { type: string; data: Record<string, unknown> }

/** 出站消息帧：客户端 → core，身份由客户端随帧携带 */
export type OutgoingMessageFrame = {
    type: 'message'
    messageId: string
    userId: string
    conversationId: string
    segments: FrameSegment[]
}

/** 入站消息：主进程解包后，各本地媒体的原始字节在对应段的 data.bytes 中 */
export type IncomingMessageFrame = {
    type: 'message'
    space: { from: string; id: string; conversationId?: string }
    segments: FrameSegment[]
}

/** Core 推来的工具执行事件，严格归属到某个桌面对话。 */
export type IncomingToolFrame = {
    space: { id: string; conversationId: string }
    executionId: string
    toolCallId: string
    toolName: string
    startedAt: number
} & (
    | { type: 'tool.start' }
    | { type: 'tool.end'; status: 'returned' | 'error' | 'timeout' | 'aborted'; durationMs: number; output: string }
)

/** 中断请求：会话归属与消息帧同一套规则 */
export type AbortRequest = { userId: string; conversationId?: string }

/** 渲染层可用的主进程桥接 API，类型经 index.d.ts 暴露给 renderer */
export const desktopApi = {
    getVersion: (): Promise<string> => ipcRenderer.invoke('app:get-version'),
    minimizeWindow: (): void => ipcRenderer.send('window:minimize'),
    toggleWindowMaximize: (): void => ipcRenderer.send('window:toggle-maximize'),
    closeWindow: (): void => ipcRenderer.send('window:close'),
    getWindowMaximized: (): Promise<boolean> => ipcRenderer.invoke('window:get-maximized'),
    onWindowMaximized: (cb: (maximized: boolean) => void): (() => void) => {
        const listener = (_e: IpcRendererEvent, maximized: boolean): void => cb(maximized)
        ipcRenderer.on('window:maximized', listener)
        return () => ipcRenderer.removeListener('window:maximized', listener)
    },
    getUpdateState: (): Promise<DesktopUpdateState> => ipcRenderer.invoke('app:update-state'),
    onUpdateStatus: (cb: (state: DesktopUpdateState) => void): (() => void) => {
        const listener = (_e: IpcRendererEvent, state: DesktopUpdateState): void => cb(state)
        ipcRenderer.on('app:update-status', listener)
        return () => ipcRenderer.removeListener('app:update-status', listener)
    },
    checkForUpdates: (): Promise<void> => ipcRenderer.invoke('app:check-for-updates'),
    downloadUpdate: (): Promise<void> => ipcRenderer.invoke('app:download-update'),
    installUpdate: (): Promise<void> => ipcRenderer.invoke('app:install-update'),
    /** 当前生效的设置；主进程从配置文件懒加载 */
    getSettings: (): Promise<UiSettings> => ipcRenderer.invoke('settings:get'),
    /** 保存设置并落盘配置文件，返回合并默认值后的生效状态 */
    saveSettings: (s: UiSettings): Promise<UiSettings> => ipcRenderer.invoke('settings:save', s),
    /** 当前消息通道连接状态 */
    getBackendStatus: (): Promise<BackendStatus> => ipcRenderer.invoke('backend:get-status'),
    /** 下发连接配置；主进程防抖后按需重连 */
    setBackend: (config: BackendConfig): Promise<void> => ipcRenderer.invoke('backend:apply', config),
    /** 订阅连接状态变化；返回退订函数 */
    onBackendStatus: (cb: (status: BackendStatus) => void): (() => void) => {
        const listener = (_e: IpcRendererEvent, status: BackendStatus): void => cb(status)
        ipcRenderer.on('backend:status', listener)
        return () => {
            ipcRenderer.removeListener('backend:status', listener)
        }
    },
    /** 发送一条消息帧；返回是否已交付传输层（未连接时为 false） */
    sendMessage: (frame: OutgoingMessageFrame): Promise<boolean> => ipcRenderer.invoke('backend:send', frame),
    /** 中断该对话进行中的一轮；返回是否已交付传输层 */
    abort: (request: AbortRequest): Promise<boolean> => ipcRenderer.invoke('backend:abort', request),
    /** 读取落盘的会话快照；无文件或文件损坏时为 null */
    getSessions: (): Promise<PersistedSessions | null> => ipcRenderer.invoke('sessions:get'),
    /** 写入会话快照；形状不合或超出体积上限时主进程直接丢弃 */
    saveSessions: (snapshot: PersistedSessions): Promise<void> => ipcRenderer.invoke('sessions:save', snapshot),
    /** 关闭弹窗 / 刷新时的单向写：不等回执 */
    flushSessions: (snapshot: PersistedSessions): void => {
        ipcRenderer.send('sessions:flush', snapshot)
    },
    /** 清空本地会话快照（渲染层随后会把内存里的会话也清掉） */
    clearSessions: (): Promise<void> => ipcRenderer.invoke('sessions:clear'),
    /** 用系统文件管理器打开数据目录（快照、设置都在这下面） */
    openDataDir: (): Promise<void> => ipcRenderer.invoke('system:open-data-dir'),
    /** 收到回复时喊一声；是否真弹通知由主进程按设置与窗口焦点决定 */
    notifyReply: (text: string): void => {
        ipcRenderer.send('notify:reply', text)
    },
    /** 测试通知：绕过设置与焦点判断，只验证系统能否弹出来 */
    notifyTest: (): void => {
        ipcRenderer.send('notify:test')
    },
    /** 订阅入站消息帧；返回退订函数 */
    onMessage: (cb: (frame: IncomingMessageFrame) => void): (() => void) => {
        const listener = (_e: IpcRendererEvent, frame: IncomingMessageFrame): void => cb(frame)
        ipcRenderer.on('backend:message', listener)
        return () => {
            ipcRenderer.removeListener('backend:message', listener)
        }
    },
    /** 订阅工具执行事件；返回退订函数 */
    onToolEvent: (cb: (frame: IncomingToolFrame) => void): (() => void) => {
        const listener = (_e: IpcRendererEvent, frame: IncomingToolFrame): void => cb(frame)
        ipcRenderer.on('backend:tool-event', listener)
        return () => ipcRenderer.removeListener('backend:tool-event', listener)
    },
    /** 弹出文件/图片选择对话框并返回原始字节 */
    pickFiles: (kind: 'image' | 'file'): Promise<PickedFile[]> => ipcRenderer.invoke('dialog:pick', kind),
    /** 保存收到的文件：弹保存对话框，返回最终路径；取消为 null */
    saveFile: (name: string, bytes: ArrayBuffer): Promise<string | null> =>
        ipcRenderer.invoke('file:save', { name, bytes }),
    /** 用系统默认程序打开 http(s) 链接 */
    openExternal: (uri: string): Promise<void> => ipcRenderer.invoke('file:open-external', uri),
    // ===== 本地内置核心 =====
    /** 本地核心当前状态 */
    getCoreStatus: (): Promise<CoreStatus> => ipcRenderer.invoke('core:get-status'),
    /** 取启动日志缓冲（尾部 500 行） */
    getCoreLogs: (): Promise<CoreLogLine[]> => ipcRenderer.invoke('core:get-logs'),
    /** 首启解压状态快照（extracting/error 时渲染层显示加载界面） */
    getCoreSetup: (): Promise<CoreSetupState> => ipcRenderer.invoke('core:setup:get'),
    /** 重试首启解压并拉起核心 */
    retryCoreSetup: (): Promise<void> => ipcRenderer.invoke('core:setup:retry'),
    /** 订阅首启解压状态变化；返回退订函数 */
    onCoreSetup: (cb: (state: CoreSetupState) => void): (() => void) => {
        const listener = (_e: IpcRendererEvent, state: CoreSetupState): void => cb(state)
        ipcRenderer.on('core:setup', listener)
        return () => {
            ipcRenderer.removeListener('core:setup', listener)
        }
    },
    /** 启动本地核心；已在运行时主进程抛错 */
    startCore: (): Promise<CoreStatus> => ipcRenderer.invoke('core:start'),
    /** 停止本地核心（API 优雅退出 + 超时强杀），等待退出后返回 */
    stopCore: (): Promise<CoreStatus> => ipcRenderer.invoke('core:stop'),
    /** 重启本地核心 */
    restartCore: (): Promise<CoreStatus> => ipcRenderer.invoke('core:restart'),
    /** 读取本地核心的 config.json */
    getCoreConfig: (): Promise<CoreConfig> => ipcRenderer.invoke('core:config:get'),
    /** 保存本地核心配置补丁（深合并落盘；运行中需重启核心生效） */
    saveCoreConfig: (patch: CoreConfig): Promise<CoreConfig> => ipcRenderer.invoke('core:config:save', patch),
    /** 读取本地核心的系统提示词 */
    getCorePrompt: (): Promise<string> => ipcRenderer.invoke('core:prompt:get'),
    /** 保存本地核心的系统提示词，下一轮对话生效 */
    saveCorePrompt: (text: string): Promise<string> => ipcRenderer.invoke('core:prompt:save', text),
    /** 用系统文件管理器打开本地核心的配置目录（config.json、提示词、技能、微信凭证都在这下面） */
    openCoreConfigDir: (): Promise<void> => ipcRenderer.invoke('core:open-config-dir'),
    /** 订阅本地核心状态变化；返回退订函数 */
    onCoreStatus: (cb: (status: CoreStatus) => void): (() => void) => {
        const listener = (_e: IpcRendererEvent, status: CoreStatus): void => cb(status)
        ipcRenderer.on('core:status', listener)
        return () => {
            ipcRenderer.removeListener('core:status', listener)
        }
    },
    /** 订阅本地核心日志行；返回退订函数 */
    onCoreLog: (cb: (line: CoreLogLine) => void): (() => void) => {
        const listener = (_e: IpcRendererEvent, line: CoreLogLine): void => cb(line)
        ipcRenderer.on('core:log', listener)
        return () => {
            ipcRenderer.removeListener('core:log', listener)
        }
    },
}

export type DesktopApi = typeof desktopApi
