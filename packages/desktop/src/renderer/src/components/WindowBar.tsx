import { useEffect, useState } from 'react'
import type { UiSettings } from '../../../shared/settings.ts'
import { CloseIcon } from './icons'
import './WindowBar.css'

export function WindowBar({ closeAction }: { closeAction: UiSettings['windowCloseAction'] }) {
    const [maximized, setMaximized] = useState(false)
    const api = window.desktop

    useEffect(() => {
        let receivedEvent = false
        const unsubscribe = api?.onWindowMaximized?.((value) => {
            receivedEvent = true
            setMaximized(value)
        })
        api?.getWindowMaximized?.().then((value) => {
            if (!receivedEvent) setMaximized(value)
        }).catch(() => {})
        return () => {
            receivedEvent = true
            unsubscribe?.()
        }
    }, [api])

    if (!api?.closeWindow) return null

    const maximizeLabel = maximized ? '还原窗口' : '最大化'
    const closeLabel = closeAction === 'tray' ? '关闭窗口并隐藏到托盘' : '关闭窗口并退出应用'

    return (
        <header className="window-bar" aria-label="窗口控制">
            <button type="button" aria-label="最小化" title="最小化" onClick={api.minimizeWindow}>
                <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeLinecap="round" aria-hidden="true">
                    <path d="M3.5 8.5h9" />
                </svg>
            </button>
            <button type="button" aria-label={maximizeLabel} title={maximizeLabel} onClick={api.toggleWindowMaximize}>
                <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                    <path d={maximized ? 'M5.5 5.5v-2h7v7h-2M3.5 5.5h7v7h-7z' : 'M3.5 3.5h9v9h-9z'} />
                </svg>
            </button>
            <button type="button" className="window-close" aria-label={closeLabel} title={closeLabel} onClick={api.closeWindow}>
                <CloseIcon />
            </button>
        </header>
    )
}
