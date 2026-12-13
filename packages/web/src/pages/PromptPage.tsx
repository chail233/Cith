/**
 * 个性提示词页：首次保存才创建文件。
 *
 * 保存即写回文件，下一回合生效（无需重启）；有未保存修改时轮询结果不覆盖草稿。
 */
import { useEffect, useRef, useState } from "react";
import { Card, ErrorBanner, Loading } from "../components/ui";
import { usePolling } from "../hooks/usePolling";
import { rpc } from "../api/client";
import type { PromptDoc } from "../types";
import "./PromptPage.css";

interface Notice {
    tone: "ok" | "err";
    text: string;
}

export default function PromptPage() {
    const { data, error, loading, refresh } = usePolling(() => rpc<PromptDoc>("get_personality_prompt"));
    const [draft, setDraft] = useState("");
    /** 有未保存修改时不用服务端数据覆盖草稿，避免刷新冲掉输入 */
    const [dirty, setDirty] = useState(false);
    const [saving, setSaving] = useState(false);
    const [notice, setNotice] = useState<Notice | null>(null);
    /** 已灌过草稿的服务端快照：同一份数据只灌一次 */
    const syncedRef = useRef<PromptDoc | null>(null);

    useEffect(() => {
        if (!data || data === syncedRef.current || dirty) return;
        syncedRef.current = data;
        setDraft(data.text);
    }, [data, dirty]);

    const save = async () => {
        setSaving(true);
        setNotice(null);
        try {
            const doc = await rpc<PromptDoc>("set_personality_prompt", { text: draft });
            setDraft(doc.text);
            setDirty(false);
            setNotice({ tone: "ok", text: `已保存到 ${doc.path}，下一回合生效` });
            await refresh();
        }
        catch (err) {
            setNotice({ tone: "err", text: err instanceof Error ? err.message : String(err) });
        }
        finally {
            setSaving(false);
        }
    };

    return (
        <div className="page">
            {notice && <div className={`notice notice-${notice.tone}`}>{notice.text}</div>}
            {error && <ErrorBanner message={`获取个性提示词失败：${error}`} onRetry={refresh} />}

            <Card
                title="个性提示词"
                extra={
                    <button type="button" className="btn btn-ghost btn-sm" disabled={saving} onClick={() => void refresh()}>
                        读取磁盘
                    </button>
                }
            >
                <p className="text-muted config-hint">
                    设置称呼、语气和回复偏好。首次保存时自动创建个性提示词文件，下一轮对话生效。清空并保存即可停用。
                </p>

                <div className="prompt-meta">
                    <span>{data?.updatedAt ? `更新时间：${new Date(data.updatedAt).toLocaleString()}` : "尚未设置"}</span>
                    <span>字符数：{draft.length}</span>
                    <span>体积：{new TextEncoder().encode(draft).length} 字节</span>
                    {dirty && <span>有未保存修改</span>}
                </div>

                {loading && !data ? (
                    <Loading text="正在读取个性提示词..." />
                ) : data && (
                    <>
                        <textarea
                            className="prompt-editor"
                            aria-label="个性提示词"
                            placeholder="例如，请叫我小林。回答先说结论，再给出具体步骤。"
                            readOnly={saving}
                            value={draft}
                            spellCheck={false}
                            onChange={(e) => {
                                setDraft(e.target.value);
                                setDirty(e.target.value !== data.text);
                                setNotice(null);
                            }}
                        />
                        <div className="prompt-toolbar">
                            <button
                                type="button"
                                className="btn btn-ghost btn-sm"
                                disabled={!dirty || saving}
                                onClick={() => {
                                    setDraft(data?.text ?? "");
                                    setDirty(false);
                                    setNotice(null);
                                }}
                            >
                                放弃修改
                            </button>
                            <button
                                type="button"
                                className="btn btn-primary btn-sm"
                                disabled={saving || !dirty}
                                onClick={() => void save()}
                            >
                                {saving ? "保存中..." : dirty ? "保存并生效" : "无改动"}
                            </button>
                        </div>
                    </>
                )}
            </Card>
        </div>
    );
}
