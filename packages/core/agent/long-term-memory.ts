/** 预留长期记忆写入接口。 */
export async function addMemory(): Promise<never> {
    throw new Error("长期记忆写入尚未接入");
}

/** 预留长期记忆查询接口。 */
export async function searchMemory(): Promise<never> {
    throw new Error("长期记忆查询尚未接入");
}
