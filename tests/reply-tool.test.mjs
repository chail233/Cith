/**
 * 适配器发言工具测试
 *
 * 覆盖范围：
 * - 工具 schema 由各适配器自己的能力集生成：OneBot 有 mention/reply，微信没有，两边互不影响
 * - 发言当场直发，真实发送结果以 assistant.tool_calls + tool 消息成对回写，发言后仍可继续循环
 * - 结束工具在整批工具处理完毕后生效，支持与最终发言同批调用或单独静默结束
 * - 收敛点（每满 toolChainConvergeRounds 轮工具批次）用 tool_choice 强制调发言工具，工具表不变，随后恢复普通轮
 * - 发言是唯一出口：不调工具时的纯文本先纠偏重试一次，仍犯则桥接发送；没有适配器直接报错
 */
import { test, beforeEach, mock } from "node:test";
import assert from "node:assert/strict";

import { buildReplyTool, REPLY_TOOL_NAME } from "../packages/core/bot/adapters/reply-tool.ts";
import { imageCap, textCap } from "../packages/core/bot/adapters/reply-segment-caps.ts";
import OnebotAdapter from "../packages/core/bot/adapters/OnebotAdapter.ts";
import WechatBotAdapter from "../packages/core/bot/adapters/WechatBotAdapter.ts";
import finishTurnTool, { FINISH_TURN_TOOL_NAME } from "../packages/core/agent/tools/finish-turn.ts";
import config from "../packages/core/config.js";

// ---------------------------------------------------------------- 能力集

/** 工具定义里可用的消息段类型（按声明顺序） */
function segmentTypes(tool) {
    const { items } = tool.definition.function.parameters.properties.segments;
    return items.oneOf.map((item) => item.properties.type.enum[0]);
}

/** 一个不连网的空适配器替身：只用到构造参数，不会真正发送 */
const noop = async () => {};

test("OneBot 与微信的能力集各自独立", () => {
    const onebot = new OnebotAdapter(noop, { send() {} });
    const wechat = new WechatBotAdapter(noop, {});

    assert.deepEqual(segmentTypes(onebot.replyTool()), ["text", "image", "file", "voice", "mention", "reply"]);
    // 微信协议发不了 @ 和引用，模型侧根本看不到这两个段
    assert.deepEqual(segmentTypes(wechat.replyTool()), ["text", "image", "file"]);
    assert.equal(onebot.replyTool().definition.function.name, REPLY_TOOL_NAME);
    assert.equal(onebot.replyTool().kind, "reply");
});

/** 群聊 Space 替身 */
const groupSpace = { from: "group", id: "g1", channel: "onebot" };

test("OneBot 发言执行：reply/mention 攒到下一个内容段合并发送", async () => {
    const frames = [];
    const adapter = new OnebotAdapter(noop, { send: (payload) => frames.push(JSON.parse(payload)) });

    await adapter.sendReply(groupSpace, [
        { type: "reply", data: { id: "m1" } },
        { type: "mention", data: { id: "u1" } },
        { type: "text", data: { text: "收到" } },
    ]);

    assert.equal(frames.length, 1, "三段合成一条 OneBot 消息");
    assert.deepEqual(frames[0].params.message, [
        { type: "reply", data: { id: "m1" } },
        { type: "at", data: { qq: "u1" } },
        { type: "text", data: { text: "收到" } },
    ]);
});

test("OneBot 发言执行：reply 落单丢弃，mention 落单单发", async () => {
    const frames = [];
    const adapter = new OnebotAdapter(noop, { send: (payload) => frames.push(JSON.parse(payload)) });

    await adapter.sendReply(groupSpace, [
        { type: "reply", data: { id: "m1" } },
        { type: "mention", data: { id: "u1" } },
    ]);

    assert.equal(frames.length, 1);
    assert.deepEqual(frames[0].params.message, [{ type: "at", data: { qq: "u1" } }]);
});

test("发言工具部分段不合法时照发合法段", async () => {
    const tool = buildReplyTool([textCap(), imageCap()]);
    const adapter = fakeAdapter();

    const mixed = await tool.execute({
        segments: [
            { type: "text", data: { text: "", extra: 1 } },
            { type: "mention", data: { id: "1" } },
            { type: "image", data: { media: { uri: "core/stickers/images/S1/001.jpg" } } },
        ],
    }, { adapter });
    // 合法段的字段原样透传，如何发送由适配器决定。
    const expected = [
        { type: "text", data: { text: "", extra: 1 } },
        { type: "image", data: { media: { uri: "core/stickers/images/S1/001.jpg" } } },
    ];
    assert.deepEqual(mixed, {
        acts: expected,
        receipt: "消息已发送",
    });
    assert.deepEqual(adapter.sent, [expected], "mention 被过滤，其余整组交给适配器执行");
});

test("一条都解析不出来时返回错误文本", async () => {
    const tool = buildReplyTool([textCap()]);

    const bad = await tool.execute({ segments: [{ type: "mention", data: { id: "1" } }] });
    assert.equal(typeof bad, "string");
    assert.match(bad, /当前通道不支持/);

    const noParam = await tool.execute({});
    assert.equal(typeof noParam, "string");
    assert.match(noParam, /segments/);
});

// ---------------------------------------------------------------- Agent 集成

/** 每次请求的入参（供断言） */
const calls = [];
/** 待返回的响应队列 */
let responses = [];

mock.module("../packages/core/agent/client.ts", {
    namedExports: {
        callLLM: async (opts) => {
            calls.push(opts);
            assert.ok(responses.length > 0, "发起了预期之外的模型请求");
            const response = responses.shift();
            return typeof response === "function" ? response() : response;
        },
    },
});
mock.module("../packages/core/agent/tools.js", {
    namedExports: {
        getAllTools: () => [finishTurnTool.definition],
        callTool: async (call) => call.function.name === FINISH_TURN_TOOL_NAME ? finishTurnTool.execute() : "ok",
    },
});
mock.module("../packages/core/agent/skill.js", {
    namedExports: { reloadSkills: async () => {}, skills: [] },
});
// 快照落盘与本测试无关，mock 成 no-op 以免写进真实数据根
mock.module("../packages/core/agent/session-store.ts", {
    namedExports: { scheduleSessionSave: () => {} },
});

const { default: Agent } = await import("../packages/core/agent/Agent.ts");
let chatAgent;
mock.module("../packages/core/agent/AgentManager.ts", {
    namedExports: { getAgent: () => chatAgent },
});
const { default: aiChat } = await import("../packages/core/pipeline/handlers/ai-chat.js");

/** 只记录写入的记忆替身 */
function fakeMemory() {
    return {
        added: [],
        msgWithoutChat: 0,
        tryBeginRequest: () => true,
        endRequest: () => {},
        compactIfNeeded: () => 0,
        maybeSummarize: () => false,
        getMidSummary: () => "",
        getAll: () => [],
        snapshot: () => ({ messages: [], midSummary: "", msgWithoutChat: 0 }),
        add(msg) { this.added.push(msg); },
    };
}

/** 构造一条「调用发言工具」的模型响应 */
function replyToolCall(param, content) {
    return {
        message: {
            content,
            tool_calls: [{ id: "call_1", function: { name: REPLY_TOOL_NAME, arguments: JSON.stringify(param) } }],
        },
        usage: null,
    };
}

/** 构造一条「调用普通工具」的模型响应 */
function toolCall(name) {
    return {
        message: {
            content: null,
            tool_calls: [{ id: `call_${name}`, function: { name, arguments: "{}" } }],
        },
        usage: null,
    };
}

/** 把结束请求放在本批其他调用之前，确认处理顺序不依赖它的位置 */
function finishWith(response) {
    response.message.tool_calls.unshift(...toolCall(FINISH_TURN_TOOL_NAME).message.tool_calls);
    return response;
}

/** 当前会话的适配器替身：只有 text / image 两种能力，记录全部直发内容（发言整组段 + 桥接纯文本） */
function fakeAdapter() {
    const tool = buildReplyTool([textCap(), imageCap()]);
    const sent = [];
    return {
        replyTool: () => tool,
        sent,
        async sendReply(_space, acts) {
            sent.push(acts);
            return { attempts: acts.length, failures: [] };
        },
        async sendMsg(_space, message) { sent.push(message); },
    };
}

/** 跑一轮 Agent，返回适配器替身（含 sent 直发记录） */
async function runOnce(memory, ctx = { adapter: fakeAdapter() }) {
    const agent = new Agent({ sessionId: "test", memory });
    await agent.run(ctx);
    return ctx.adapter;
}

beforeEach(() => {
    calls.length = 0;
    responses = [];
});

test("结束工具与发言、普通工具同批调用：整批执行并写回后立即收尾", async () => {
    // 模型在 tool_calls 前夹带的自由文本应被忽略
    const response = finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "在" } }] }, "我马上说"));
    response.message.tool_calls.push(...toolCall("manage_plan").message.tool_calls);
    responses = [response];
    const memory = fakeMemory();
    const adapter = fakeAdapter();

    await runOnce(memory, { adapter });

    assert.equal(calls.length, 1, "结束工具生效后不应再请求模型");
    assert.equal(calls[0].tools[0].function.name, REPLY_TOOL_NAME, "发言工具应排在工具表首位");
    assert.ok(calls[0].tools.some((tool) => tool.function.name === FINISH_TURN_TOOL_NAME));
    assert.deepEqual(adapter.sent, [[{ type: "text", data: { text: "在" } }]], "消息经适配器实际发出");

    const callIds = memory.added.flatMap((m) => m.tool_calls?.map((call) => call.id) ?? []);
    assert.deepEqual(callIds, ["call_finish_turn", "call_manage_plan", "call_1"]);
    assert.deepEqual(
        memory.added.filter((m) => m.role === "tool"),
        [
            { role: "tool", tool_call_id: "call_finish_turn", content: "已请求在当前工具批次处理完毕后结束循环" },
            { role: "tool", tool_call_id: "call_manage_plan", content: "ok" },
            { role: "tool", tool_call_id: "call_1", content: "消息已发送" },
        ],
        "每个调用都应有配对的 tool 回执",
    );
    assert.ok(memory.added.some((m) => Array.isArray(m.content?.action)), "发言应写入 assistant 记忆");
});

test("单独发言继续循环，下一批可只调用结束工具", async () => {
    const acts = [{ type: "text", data: { text: "已发送" } }];
    responses = [replyToolCall({ segments: acts }), toolCall(FINISH_TURN_TOOL_NAME)];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, 2);
    assert.deepEqual(adapter.sent, [acts]);
    assert.deepEqual(memory.added.flatMap((m) => m.content?.action ? [m.content.action] : []), [acts]);
});

test("同一轮既有工具又有发言时，话当场发出并继续跑工具", async () => {
    responses = [
        {
            message: {
                content: null,
                tool_calls: [
                    { id: "a", function: { name: "run_shell", arguments: "{}" } },
                    {
                        id: "b",
                        function: {
                            name: REPLY_TOOL_NAME,
                            arguments: JSON.stringify({ segments: [{ type: "text", data: { text: "我先查一下" } }] }),
                        },
                    },
                ],
            },
            usage: null,
        },
        finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "查完了" } }] })),
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, 2, "工具跑完应继续下一轮，而不是直接收尾");
    assert.ok(
        memory.added.some((m) => m.tool_calls?.[0]?.function.name === "run_shell"),
        "普通工具的调用骨架照旧写回",
    );
    assert.ok(
        memory.added.some((m) => m.role === "tool" && m.content === "ok"),
        "普通工具的执行结果随 tool 回执写回",
    );
    // 同轮说的那句当场发出，末尾的结论再发一条，共两条
    assert.deepEqual(adapter.sent, [
        [{ type: "text", data: { text: "我先查一下" } }],
        [{ type: "text", data: { text: "查完了" } }],
    ]);
    const said = memory.added.filter((m) => Array.isArray(m.content?.action));
    assert.equal(said.length, 2, "两次发言都应写进记忆");
});

test("同轮发言参数不合法时工具照跑，改好后再发", async () => {
    responses = [
        {
            message: {
                content: null,
                tool_calls: [
                    { id: "a", function: { name: "run_shell", arguments: "{}" } },
                    {
                        id: "b",
                        function: {
                            name: REPLY_TOOL_NAME,
                            arguments: JSON.stringify({ segments: [{ type: "video", data: {} }] }),
                        },
                    },
                ],
            },
            usage: null,
        },
        finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "查完了" } }] })),
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, 2, "发言失败不该中断循环");
    assert.ok(memory.added.some((m) => m.role === "tool" && m.tool_call_id === "a" && m.content === "ok"));
    assert.ok(
        memory.added.some((m) => m.role === "tool" && String(m.content).includes("当前通道不支持")),
        "错误应随 tool 回执回填给模型",
    );
    assert.deepEqual(adapter.sent, [[{ type: "text", data: { text: "查完了" } }]]);
});

test("发言工具传空数组后继续循环，单独调用结束工具可静默收尾", async () => {
    responses = [replyToolCall({ segments: [] }), toolCall(FINISH_TURN_TOOL_NAME)];
    const memory = fakeMemory();
    const adapter = fakeAdapter();

    await runOnce(memory, { adapter });

    assert.equal(calls.length, 2, "空数组表示不发消息，后续可显式结束");
    assert.equal(calls[0].tools[0].function.parameters.properties.segments.minItems, undefined);
    assert.equal(adapter.sent.length, 0, "空数组不应触发任何发送");
    const silent = memory.added.find((m) => Array.isArray(m.content?.action));
    assert.ok(silent, "应写入一条 assistant 痕迹");
    assert.deepEqual(silent.content.action, []);
    assert.ok(
        memory.added.some((m) => m.role === "tool" && m.content === "已确认本轮不发言"),
        "不发言的选择也应有回执",
    );
    assert.equal(memory.msgWithoutChat, 0, "不发言不该重置主动聊天计数");
});

test("模型没调任何工具且正文为空时本轮不发言", async () => {
    responses = [{ message: { content: null }, usage: null }];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, 1, "真沉默就是本轮结论，不该再追问");
    assert.equal(adapter.sent.length, 0, "没有内容不该触发发送");
    assert.ok(memory.added.some((m) => Array.isArray(m.content?.action)), "仍应留下「本轮没说话」的记忆痕迹");
});

test("纯文本作答时先纠偏重试，改用发言工具后正常发出", async () => {
    responses = [
        { message: { content: "我觉得这个话题挺有意思的" }, usage: null },
        finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "这个话题确实有意思" } }] })),
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, 2, "纯文本应回填纠偏后再请求一次");
    assert.ok(
        memory.added.some((m) => String(m.content?.text ?? "").includes("没有调用 send_message")),
        "纠偏原因应写回上下文",
    );
    assert.deepEqual(adapter.sent, [[{ type: "text", data: { text: "这个话题确实有意思" } }]]);
});

test("纠偏后仍纯文本时桥接成文本段发出", async () => {
    responses = [
        { message: { content: "第一版答案" }, usage: null },
        { message: { content: "第二版答案" }, usage: null },
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, 2, "桥接前只纠偏一次，不再无限重试");
    assert.deepEqual(adapter.sent, ["第二版答案"], "把最后一次正文当发言发出");
    assert.ok(memory.added.some((m) => Array.isArray(m.content?.action)), "桥接的发言照常写入 assistant 记忆");
});

for (const [label, first] of [
    ["普通工具", toolCall("run_shell")],
    ["结束工具", toolCall(FINISH_TURN_TOOL_NAME)],
    ["静默收尾", { message: { content: null }, usage: null }],
]) {
    test(`在途请求返回${label}时，连发的用户消息只强制下一步回应一次`, async () => {
        const memory = fakeMemory();
        memory.getAll = () => memory.added.slice();
        chatAgent = new Agent({ sessionId: "test", memory });
        const adapter = fakeAdapter();
        const send = (text) => aiChat({
            adapter, space: { from: "user", id: "u1" }, userId: "u1",
            message: [{ type: "text", data: { text } }],
        });
        const segments = [{ type: "text", data: { text: "正在编译，还没完成" } }];
        responses = [
            async () => {
                await send("进度如何？");
                await send("编译完了吗？");
                assert.equal(calls.length, 1, "插话不能并发启动新循环");
                return first;
            },
            replyToolCall({ segments }),
            toolCall(FINISH_TURN_TOOL_NAME),
        ];

        await send("开始编译");

        assert.deepEqual(calls.map(c => c.toolChoice?.function.name), [undefined, REPLY_TOOL_NAME, undefined]);
        assert.deepEqual(calls[1].tools, calls[0].tools);
        assert.deepEqual(calls[1].messages.filter(m => m.role === "user").map(m => m.content.message[0].data.text),
            ["开始编译", "进度如何？", "编译完了吗？"]);
        assert.deepEqual(adapter.sent, [segments]);
    });
}

test("到达收敛点时用 tool_choice 强制调用发言工具，工具表不变，汇报后继续循环", async () => {
    const every = config.toolChainConvergeRounds;
    responses = [
        ...Array.from({ length: every }, () => toolCall("run_shell")),
        replyToolCall({ segments: [{ type: "text", data: { text: "阶段性进展" } }] }),
        ...Array.from({ length: every }, () => toolCall("run_shell")),
        replyToolCall({ segments: [{ type: "text", data: { text: "后续进展" } }] }),
        finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "做完了" } }] })),
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, 2 * every + 3, "每满一个间隔就发起一次收敛请求");
    const converge = calls[every];
    for (const call of calls) assert.deepEqual(call.tools, calls[0].tools, "每轮工具定义与顺序保持一致");
    assert.equal(converge.tools[0].function.name, REPLY_TOOL_NAME, "发言工具仍在首位");
    assert.equal(converge.toolChoice.function.name, REPLY_TOOL_NAME, "收敛轮用 tool_choice 硬约束必须调发言工具");
    assert.deepEqual(calls.flatMap((call, i) => call.toolChoice ? [i] : []), [every, 2 * every + 1]);
    assert.equal(calls[0].toolChoice, undefined, "普通轮不做 tool_choice 约束");
    assert.match(converge.messages.at(-1).content, /收敛轮/, "汇报要求仍追加在消息尾部");
    assert.notEqual(calls[every + 1].messages.at(-1).content, converge.messages.at(-1).content);
    assert.ok(
        !calls[every + 1].messages.some((m) => String(m.content).includes("收敛轮")),
        "汇报过就不再重复追加要求",
    );
    assert.deepEqual(adapter.sent, [
        [{ type: "text", data: { text: "阶段性进展" } }],
        [{ type: "text", data: { text: "后续进展" } }],
        [{ type: "text", data: { text: "做完了" } }],
    ], "汇报后还能继续发言并正常结束");
});

test("端点不认强制 tool_choice 时退回普通请求，循环照旧继续", async () => {
    const every = config.toolChainConvergeRounds;
    responses = [
        ...Array.from({ length: every }, () => toolCall("run_shell")),
        "LLM API 调用失败:tool_choice 不支持指定函数",
        replyToolCall({ segments: [{ type: "text", data: { text: "进展" } }] }),
        finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "完成" } }] })),
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, every + 3, "强制请求失败后同一收敛点再发一次普通请求");
    assert.equal(calls[every].toolChoice.function.name, REPLY_TOOL_NAME);
    assert.equal(calls[every + 1].toolChoice, undefined, "退回的请求不再带 tool_choice");
    assert.match(calls[every + 1].messages.at(-1).content, /收敛轮/, "退回时靠尾部说明催汇报");
    assert.deepEqual(adapter.sent, [
        [{ type: "text", data: { text: "进展" } }],
        [{ type: "text", data: { text: "完成" } }],
    ]);
});

test("收敛点模型改用其他工具时，下一轮恢复普通请求", async () => {
    const every = config.toolChainConvergeRounds;
    responses = [
        ...Array.from({ length: every + 1 }, () => toolCall("run_shell")),
        finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "收" } }] })),
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, every + 2);
    assert.ok(
        calls.every((call) => call.tools.length === calls[0].tools.length),
        "每一轮工具表都相同，不会因收敛而换表",
    );
    assert.doesNotMatch(calls[every - 1].messages.at(-1).content, /收敛轮/, "未到收敛点不加要求");
    assert.match(calls[every].messages.at(-1).content, /收敛轮/);
    assert.equal(calls[every + 1].toolChoice, undefined);
    assert.ok(!calls[every + 1].messages.some((m) => String(m.content).includes("收敛轮")));
    assert.deepEqual(adapter.sent, [[{ type: "text", data: { text: "收" } }]]);
});

test("收敛轮传空数组后恢复普通轮", async () => {
    const every = config.toolChainConvergeRounds;
    responses = [
        ...Array.from({ length: every }, () => toolCall("run_shell")),
        replyToolCall({ segments: [] }),
        finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "收" } }] })),
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, every + 2);
    assert.equal(calls[every].toolChoice.function.name, REPLY_TOOL_NAME);
    assert.equal(calls[every + 1].toolChoice, undefined);
    assert.deepEqual(adapter.sent, [[{ type: "text", data: { text: "收" } }]]);
});

for (const [label, content] of [["空响应", null], ["纯文本", "阶段性进展"]]) {
    test(`收敛轮返回${label}后恢复普通轮，可静默结束`, async () => {
        const every = config.toolChainConvergeRounds;
        responses = [
            ...Array.from({ length: every }, () => toolCall("run_shell")),
            { message: { content }, usage: null },
            toolCall(FINISH_TURN_TOOL_NAME),
        ];
        const memory = fakeMemory();

        const adapter = await runOnce(memory);

        assert.equal(calls.length, every + 2);
        assert.equal(calls[every].toolChoice.function.name, REPLY_TOOL_NAME);
        assert.equal(calls[every + 1].toolChoice, undefined);
        assert.deepEqual(adapter.sent, []);
        assert.ok(memory.added.some((m) => m.tool_calls?.some((call) => call.function.name === FINISH_TURN_TOOL_NAME)));
    });
}

test("收敛轮发送失败后恢复普通轮并保留失败回执", async () => {
    const every = config.toolChainConvergeRounds;
    responses = [
        ...Array.from({ length: every }, () => toolCall("run_shell")),
        replyToolCall({ segments: [{ type: "text", data: { text: "进展" } }] }),
        toolCall(FINISH_TURN_TOOL_NAME),
    ];
    const memory = fakeMemory();
    const adapter = fakeAdapter();
    adapter.sendReply = async () => ({ attempts: 1, failures: ["发送失败"] });

    await runOnce(memory, { adapter });

    assert.equal(calls.length, every + 2);
    assert.equal(calls.at(-2).toolChoice.function.name, REPLY_TOOL_NAME);
    assert.equal(calls.at(-1).toolChoice, undefined);
    assert.equal(memory.added.filter((m) => m.role === "tool" && m.content === "消息全部发送失败：发送失败").length, 1);
});

test("当前通道没有发言工具时直接报错，不退回文本", async () => {
    responses = [{ message: { content: "随便说点什么" }, usage: null }];
    const memory = fakeMemory();

    await runOnce(memory, {});

    assert.equal(calls.length, 0, "拿不到发言工具就不该请求模型");
    const errorTrace = memory.added.find((m) => Array.isArray(m.content?.action));
    assert.ok(errorTrace, "应留一条 assistant 记忆痕迹");
    assert.match(errorTrace.content.action[0].data.text, /^ERROR:/);
});

test("收敛点之前不会提前掐断循环", async () => {
    const every = config.toolChainConvergeRounds;
    responses = [
        ...Array.from({ length: every - 1 }, () => toolCall("run_shell")),
        finishWith(replyToolCall({ segments: [{ type: "text", data: { text: "收" } }] })),
    ];
    const memory = fakeMemory();

    const adapter = await runOnce(memory);

    assert.equal(calls.length, every, "没到收敛点就是普通的工具轮");
    assert.ok(calls.every((call) => call.tools.length > 1), "每轮都带全量工具表");
    assert.deepEqual(adapter.sent, [[{ type: "text", data: { text: "收" } }]]);
});
