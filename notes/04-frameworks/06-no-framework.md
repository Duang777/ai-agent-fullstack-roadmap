# 4.6 框架取舍：何时不用框架

> 第 4 部分 · 第 6 课 ｜ 预计 3–4 小时 ｜ 前置：3.2 Agent Loop、3.4 长任务 Agent、3.5 Agent 状态与数据模型、4.1–4.5 全部
>
> 配套练习：`projects/29-no-framework/`（纯 Go 标准库，15 个测试）。不依赖任何 agent 框架，手写一个可以上线的工具循环：步数和 token 预算两种上限，撞到时返回错误而不是空回答；工具抛错、工具不存在、参数解码失败、panic、超时都变成交给模型的错误结果；同一步的工具按并发上限执行，结果按调用顺序写回；只重试可重试的模型错误；审批状态是一个可以 `json.Marshal` 的 `State`，用参数指纹绑定审批和执行；已经执行过的调用记在 `Done` 里，恢复时不会重复执行；最后把同一份对话分别翻译成 Anthropic Messages 和 OpenAI Responses 的请求体，看 provider 之间差在哪。

## 读前说明

模块 04 前五课各讲了一个（或一组）框架。这一课回答最后一个问题：什么时候不用它们。

先说结论：**框架省掉的是你写代码的时间，代价是你要理解它的默认值，并跟着它的版本走。** 下面几种情况，自己写往往更划算：

- 循环本身很简单（一个模型、几个工具），而你又需要完全控制状态格式、错误处理和审批；
- 你的语言里没有成熟的框架，或者框架的抽象和你的系统对不上；
- 状态要存进你已有的数据库和任务系统，不想再维护一份框架定义的格式。

反过来，下面几种情况用框架更划算：要支持多家模型和流式 UI、要持久化的长流程（审批隔天才来、进程会重启）、团队需要现成的 trace 和调试界面、项目处在快速验证阶段。

这一课的依据：

- Anthropic《Building effective agents》（2024-12-19 发布）。文章开头加了一条说明：其中描述的很多工具生态自 2024 年 12 月以来已经变了。但关于框架的那一节仍然适用：框架简化了调用模型、定义和解析工具、串联调用这些底层工作，但多出来的抽象层会遮住底下的 prompt 和响应，让调试变难，也让人倾向于在简单方案就够的时候加复杂度。它的建议是先直接用模型 API，很多模式几行代码就能实现；如果用框架，要弄懂底层代码，“对底层的错误假设”是客户出错的常见原因。
- 4.1–4.5 课里测出来的各框架行为（每一条在当时的课件里都有测试）。
- npm registry 的发版记录（2026-12-02 查询）。
- 本课练习的代码行数（不含注释和空行）。

先想几个问题：

- 前五课的框架里，“步数上限”有几种数法？撞到上限时有几种结束方式？
- 一个手写的工具循环最少需要处理哪几种错误？
- 审批之后进程挂了，恢复时怎样保证退款不会执行两次？
- Anthropic 和 OpenAI 的工具结果格式差在哪？谁来处理这个差别？

## 1. 前五课的默认值，放在一起看

| 框架（版本） | 上限参数 | 默认值 | 数的是 | 撞到上限 |
|---|---|---|---|---|
| LangGraph（Python 1.2） | `recursion_limit` | 10,007 | super-step | 抛 `GraphRecursionError` |
| OpenAI Agents SDK（Python 0.24 / JS 0.22） | `max_turns` / `maxTurns` | 10 | 模型调用 | 抛 `MaxTurnsExceeded` |
| Claude Agent SDK | `max_turns` | 不限 | turn，最后的纯文本回答也算一轮 | `error_max_turns`，没有最终回答 |
| Eino ADK（v0.9.23） | `MaxIterations` | 20 | 模型调用 | 运行以错误结束 |
| Genkit Go（v1.14.0） | `WithMaxTurns` | 50 | 工具轮 | `ErrMaxTurnsExceeded`；设成 2 时模型被调 3 次 |
| Vercel AI SDK（7.0.183） | `stopWhen: isStepCount(n)` | `ToolLoopAgent` 20，`generateText` 1 | 模型调用 | 正常返回，`stoppedBy: 'stop-condition'`，回答为空 |
| Mastra（1.86.0） | `maxSteps` | 5 | 模型调用 | 正常返回，`finishReason: 'tool-calls'`，回答为空 |

七个框架、七种默认值，数法有三种（模型调用、工具轮、super-step），结束方式有两种（抛错、静默返回）。同样是“工具抛错”，Eino 默认让整次运行失败，Genkit 区分 `tool.Fail` 和普通错误，OpenAI Agents SDK 默认只给模型一句通用文案，AI SDK 和 Mastra 把原始消息交给模型。同样是“审批期间的状态”，有的在消息历史里，有的在 checkpoint store 里，有的是一个框架定义格式的字符串。

这些都不是框架的缺陷，是各自的设计选择。问题在于：**用框架之前，你得知道它选了什么。** 这正是 Anthropic 那句“对底层的错误假设是常见的出错原因”在说的事。前五课每一课都花了大量篇幅测这些默认值，就是因为文档不一定写，写了也不一定对（4.5 课 AI SDK 文档说 `generateText` 遇到不存在的工具会抛错，实测是交给模型）。

自己写循环时，这张表里的每一格都由你决定，并且写在你自己的代码里。

## 2. 框架替你做了什么

把前五课里框架承担的工作列出来，分成两类。

**第一类：循环本身。** 这部分本课练习全写了，核心是 `loop.go`（276 行，不含注释和空行）加 `state.go`（55 行）：

| 工作 | 练习里的实现 | 对应前面哪一课 |
|---|---|---|
| 工具循环和停止条件 | `Agent.Run` 的 `for` 循环；`MaxSteps`、`MaxTokens` | 3.2 |
| 工具错误交给模型 | `runOne` 把错误、panic、超时都变成 `IsError` 结果；未知工具列出可用工具 | 2.1、3.2 |
| 参数校验 | `Decode[T]`：严格解码，多余字段也算错，返回 `*ArgError` | 1.3、2.1 |
| 并发执行 | `execute`：信号量限流，结果按调用顺序写回 | 0.1、4.2 |
| 模型调用重试 | `generate`：只重试 `*RetryableError`，指数退避，`Sleep` 可注入 | 0.5 |
| 人工审批 | `NeedsApproval` → `State.Pending` → `Decide` → 恢复 | 3.4、4.2、4.5 |
| 可序列化状态 | `State` 直接 `json.Marshal` | 3.5 |
| 恢复时不重复执行 | `State.Done` | 3.4、4.4 |
| 观测 | `OnStep` 回调 | 第 7 模块 |

**第二类：循环外面的东西。** 这部分练习只做了一小块（`provider.go` 的请求编码），其余是你自己写时要掂量的工作量：

| 工作 | 难在哪 |
|---|---|
| 多家模型的请求和响应格式 | 工具调用、工具结果、system 指令、推理内容，每家的结构都不同，见第 5 节 |
| 流式 | 每家的流式事件不同；工具参数是分片到达的 JSON，要拼起来再解析；中途断开要能取消 |
| 推理内容的保留 | 推理模型的 reasoning item 或 thinking block 要在下一轮原样传回，否则缓存失效或报错（1.4、1.5 课） |
| 前端协议 | 把事件流转成 UI 能渲染的消息（AI SDK 的 UI 消息流、`useChat`） |
| 持久化执行 | 审批隔天才来、进程重启、多实例部署时，从数据库恢复（Mastra 的 storage、Eino 的 CheckPointStore、LangGraph 的 checkpointer） |
| 多 agent 编排 | handoff、子 agent 的上下文隔离和上限（3.3、4.2、4.3） |
| trace 和调试界面 | OpenAI 的 trace 后台、Mastra Studio、LangGraph Studio |
| MCP 客户端 | 协议版本协商、传输、MRTR（2.2、4.4） |

第一类是“一次写好就不太变”的代码，几百行，测试好写。第二类是“跟着外部世界变”的代码：模型供应商改了 API，你就得改。**框架真正值钱的是第二类。** 如果你的项目只用一家模型、不需要流式 UI、状态存在自己的数据库里，第二类里大部分你用不上，自己写循环的成本就很低。

## 3. 框架的代价

### 3.1 抽象遮住了 prompt

框架最终都是在拼一个 HTTP 请求。出问题时你要回答的是“模型这一轮到底看到了什么”。前五课的测试几乎都在做同一件事：拿到模型收到的 prompt，检查最后一条消息长什么样。用框架时，这一步需要框架提供钩子（AI SDK 的 `doGenerateCalls`、OpenAI Agents SDK 的 `ModelRequest`），而它看到的往往是框架内部的中间格式，不是最终发出去的 JSON。

自己写时，`Request` 就是你定义的结构，`AnthropicBody` / `OpenAIResponsesBody` 的输出就是要发出去的东西，测试直接对比 JSON 字符串（练习的 `TestAnthropicEncoding`）。

### 3.2 默认值和版本

第 1 节那张表是一个时间点的快照。框架升级时默认值可能变：LangGraph 的递归上限在 1.0.6–1.1.3 是 10,000，从 1.1.4 起是 10,007（4.1 课）；AI SDK 7 把 `stepCountIs` 改名为 `isStepCount`、把工具上的 `needsApproval` 废弃，并且把结果上的 `usage` 从“最后一步”改成了“所有步累计”（4.5 课）。后一个改动不会让代码编译失败，只会让你的计费数字悄悄变大。

发版频率（npm registry，2026-12-02 查询，只数正式版，不含 alpha / beta）：

| 包 | 最新正式版 | 近 30 天正式版数 | 近 365 天正式版数 |
|---|---|---|---|
| `ai` | 7.0.187（2026-12-01） | 57 | 694 |
| `@langchain/langgraph` | 1.7.6（2026-12-01） | 8 | 68 |
| `@mastra/core` | 1.86.0（2026-11-25） | 5 | 102 |
| `@openai/agents` | 0.23.1（2026-12-01） | 3 | 75 |

`ai` 平均每天将近两个正式版；`@mastra/core` 正式版不多，但 1.87.0 的 alpha 在 2026-11-29 到 12-02 四天里发了 12 个（alpha.9 到 alpha.20）。4.5 课写课时用的是 `ai` 7.0.183、`@openai/agents` 0.22.0，六天后分别到了 7.0.187 和 0.23.1。`@openai/agents` 还在 0.x，按语义化版本的约定，minor 升级就可以有破坏性变更。

这不是说频繁发版不好（修 bug、跟进模型新特性都需要），而是说：用了框架，你要么锁版本、定期升级并重跑测试，要么接受行为在你不知情时变化。前五课的练习都把版本写死在 `go.mod` / `package.json` 里，就是这个原因。

### 3.3 状态格式被框架定义

审批和恢复的状态，在 AI SDK 是消息历史，在 OpenAI Agents SDK 是 `RunState.toString()`，在 Mastra 是 storage 里的快照，在 Eino 是 gob 编码的 checkpoint。这些格式由框架决定，并且和版本绑定：4.5 课提到 `RunState` 恢复时要传“同样定义的” agent，工具改名后旧状态就恢复不了。

如果审批可能隔几天才处理，那么框架升级、工具改名、部署新版本都可能发生在“挂起”和“恢复”之间。自己定义的 `State` 是普通 JSON，字段含义你清楚，迁移脚本你能写。

### 3.4 依赖体积

4.5 课的练习装了三个框架，`node_modules` 是 229 MB、173 个顶层包（`package-lock.json` 里 257 个包）。本课练习只用 Go 标准库，没有第三方依赖。依赖多意味着供应链风险和安全更新的工作量多，这在内网部署、合规审计严格的环境里是实打实的成本。

## 4. 练习代码：一个不用框架的循环

### 4.1 类型

```go
type Message struct {
    Role        Role         // user / assistant / tool
    Text        string
    ToolCalls   []ToolCall   // assistant 要调的工具
    ToolResults []ToolResult // tool 消息里的结果
}

type Model interface {
    Generate(ctx context.Context, req Request) (Response, error)
}

type Tool struct {
    Spec          ToolSpec
    Run           func(ctx context.Context, args json.RawMessage) (string, error)
    NeedsApproval func(args json.RawMessage) bool
}
```

消息格式是你自己的，和任何一家 API 都不一样。好处是循环和工具都不依赖供应商；代价是要写翻译层（第 5 节）。

`Tool.Run` 拿到的是原始 JSON，用 `Decode[T]` 解码。`Decode` 开了 `DisallowUnknownFields`：模型多传一个字段也算参数错误。这比 JSON Schema 的 `additionalProperties: false` 多了一道保险，因为不是每家模型都严格遵守 schema。

### 4.2 循环

`Agent.Run(ctx, st)` 是唯一入口。新对话、审批后的恢复、崩溃后的重放都调它，区别只在 `st` 里有什么：

1. 如果最后一条消息是带工具调用的 assistant 消息（说明上次停在工具这一步），先处理这些调用。
2. 进入循环：检查 `ctx`、步数上限、token 预算；调模型；记步数和用量；没有工具调用就结束；有就处理调用，然后继续。

**步数上限数的是模型调用次数，检查在调模型之前。** `MaxSteps=2`、模型一直要工具：调用 2 次，两次要的工具都执行，第 3 次调用前停下。这和 AI SDK、Mastra、OpenAI Agents SDK 的数法一致（4.5 课的对比测试）。不同的是结束方式：

```go
if a.MaxSteps > 0 && st.Steps >= a.MaxSteps {
    return result(StopMaxSteps, ""), ErrMaxSteps
}
```

既返回 `Stop` 字段，也返回错误。Go 里调用方很难忽略一个非 nil 的 error，这样“撞到上限”就不会被当成“模型回答了一个空字符串”（`TestMaxStepsIsAnErrorNotAnEmptyAnswer`）。token 预算同理（`TestTokenBudget`）。

### 4.3 错误都交给模型

`TestErrorsGoBackToTheModel` 依次测了四种：工具返回错误（`订单 Z9 不存在`）、工具不存在（`unknown tool "cancel_order"; available tools: lookup_order, refund`）、参数类型不对、多了一个字段。四种都作为 `IsError: true` 的结果交给模型，循环继续。

`TestToolPanicAndTimeoutAreContained`：一个工具 panic、另一个工具超过 `ToolTimeout`。panic 被 `recover` 成错误结果，超时的工具通过 `ctx` 被取消，结果是 `tool timed out after 20ms`，两个结果按调用顺序写在同一条 tool 消息里。注意超时依赖工具自己响应 `ctx.Done()`；一个不看 `ctx` 的工具会一直阻塞。这一点所有框架都一样，框架也没法强行终止一个 goroutine 或一个 Promise。

### 4.4 并发和重试

`execute` 用一个带缓冲的 channel 当信号量。`TestConcurrencyLimitAndResultOrder` 用三个各等 15 毫秒的查询，`Concurrency` 为 0、1、2 时，同时在执行的峰值分别是 3、1、2，结果顺序始终是 c1、c2、c3。

`generate` 只重试 `*RetryableError`。哪些错误可以重试由 provider 适配层判断：429、5xx、连接重置可以；400（请求本身有问题）不行，重试多少次都一样。`TestRetryOnlyRetryableErrors` 测了三种情况：两次 429/503 后成功（退避 200ms、400ms）；400 立即失败、只调用一次；重试次数用完后报错，错误信息里有尝试次数。`Sleep` 可以注入，测试不用真等。

### 4.5 审批：状态是你的

```go
type State struct {
    Messages []Message
    Steps    int
    Usage    Usage
    Pending  map[string]PendingCall // 等审批的调用
    Done     map[string]ToolResult  // 已经执行过的调用
}
```

流程：

1. 模型要 `refund(A2, 800)`，`NeedsApproval` 返回 true。循环把它放进 `Pending`，记下参数指纹，返回 `StopApproval`。
2. 你把 `State` 存进数据库，把 `st.Undecided()` 展示给审批人，界面上带着指纹。
3. 审批人决定后，调用 `st.Decide(callID, fingerprint, Decision{...})`，再 `Run`。

`TestApprovalAcrossInstances` 在第 2、3 步之间把 `State` 序列化再反序列化，交给新的 `Agent` 和新的模型对象，第二个模型只被调用一次，退款执行一次。

**指纹**是工具名加参数的 SHA-256。它在两处起作用（`TestTamperedStateIsRejected`）：

- `Decide` 收到的指纹必须和待审批调用的指纹一致。审批界面展示的是 A2，送回来的决定却是针对 B9 的，就拒绝。
- 恢复执行前重新计算对话里那次调用的指纹。批准之后，如果存储里的参数被改了，`Run` 返回错误，工具不执行。

这和 4.5 课 AI SDK 的 `experimental_toolApprovalSecret` 解决的是同一个问题，但这里状态存在服务端，用不着 HMAC 密钥：攻击者拿不到状态。如果你的状态要交给客户端保存，就要像 AI SDK 那样用服务端密钥签名。

**拒绝**时模型看到 `not approved: 超过单笔额度`（`TestDenialReachesTheModelWithReason`）。

### 4.6 恢复时不重复执行

`Done` 记录每个已经执行过的调用的结果。处理调用时先查 `Done`，有就直接用。两个测试：

- `TestMixedStepRunsSafeCallsOnceAndWaits`：同一步里模型要了查询（不需要审批）和大额退款（需要审批）。查询立刻执行，结果进 `Done`，然后停下等审批。审批前再调一次 `Run`：不执行任何工具、不调模型，仍然返回 `StopApproval`。批准后恢复：查询不重复执行，退款执行一次，两个结果按调用顺序放在同一条 tool 消息里。
- `TestResumeAfterCrashDoesNotRepeatSideEffects`：退款执行完、结果进了 `Done`，但工具结果还没写进对话，`ctx` 就被取消了（模拟进程停止）。用这时的状态恢复，退款不会再执行，模型看到的是第一次执行的结果。

这里要说清楚边界：`Done` 只有在**写进数据库之后**才有用。如果工具执行完、`Done` 还没落盘进程就挂了，恢复时这个调用还会再执行一次。`Done` 保证的是“我这边不重复发起”，要做到“下游只生效一次”，得把调用 ID 作为幂等键传给下游（支付、发邮件），由下游去重。练习 3 就是做这件事。4.2 课讲过“批准不等于恰好一次”，是同一个问题。

## 5. 翻译层：provider 之间差在哪

`provider.go` 把同一份对话编码成两家的请求体。练习的测试用的是同一组消息：用户提问、模型调用 `lookup_order`、工具返回错误。

| | Anthropic Messages | OpenAI Responses |
|---|---|---|
| 系统指令 | 顶层 `system` | 顶层 `instructions` |
| 对话结构 | `messages`，每条有 `role` 和 `content` 块列表 | `input`，item 列表；工具调用和结果各是一个独立 item |
| 工具调用 | assistant 消息里的 `tool_use` 块，`input` 是**对象** | `function_call` item，`arguments` 是 **JSON 字符串** |
| 工具结果 | **role=user** 的消息里的 `tool_result` 块，用 `tool_use_id` 对应 | `function_call_output` item，用 `call_id` 对应 |
| 错误标记 | `is_error: true` | 没有对应字段，练习在 `output` 前加 `ERROR: ` |
| 工具定义 | `name`、`description`、`input_schema` | `type: "function"`、`name`、`description`、`parameters` |

这只是请求编码，而且只覆盖了文字和函数工具。完整的翻译层还要处理：响应解码（练习 2 写 Responses 的解码）；流式事件；推理内容（Responses 的 reasoning item、Anthropic 的 thinking 块要原样传回）；图片和文件；各家内置工具（web search、code interpreter、computer use）；错误码到“能不能重试”的映射。

**这一层是框架最值钱的地方，也是自己写最容易低估的地方。** 一个折中做法：循环自己写，模型调用用官方 SDK（`openai-go`、`anthropic-sdk-go`、各家的 TS / Python SDK），你只写“官方 SDK 的类型 ↔ 你的 `Message`”这一层映射。官方 SDK 跟着 API 走，类型齐全，比自己拼 JSON 稳。

## 6. 怎么决定

按下面的问题依次判断，前面的问题优先：

| 问题 | 倾向 |
|---|---|
| 是不是只需要一次模型调用（加检索、加几个示例）？ | 不要 agent，更不要框架。Anthropic 那篇文章的原话：很多应用优化单次调用就够了 |
| 流程是不是固定的几步？ | 写成普通代码（函数调用、`if`）或 workflow，不需要 agent 循环 |
| 要不要支持多家模型、流式 UI？ | 要：用 AI SDK 这类模型层，或者至少用官方 SDK |
| 审批或长任务要不要跨天、跨进程恢复？ | 要：要么用带持久化的框架（Mastra、LangGraph、Eino），要么自己把 `State` 存进数据库。后者在你已经有数据库和任务队列时往往更简单 |
| 状态格式要不要和你的业务数据库、审计系统对齐？ | 要：倾向自己写，或者只用框架的模型层 |
| 团队要不要现成的 trace、调试界面？ | 要：框架的优势明显；自己写就要接 OpenTelemetry（第 7 模块） |
| 有没有严格的依赖审计、内网部署要求？ | 有：倾向自己写或少依赖 |
| 是在快速验证还是长期维护？ | 验证阶段用框架快；长期维护时，框架的升级成本要算进去 |

几种常见的组合：

- **全用框架**：Next.js 产品，用 AI SDK 的 `ToolLoopAgent` 和 `useChat`，多家模型，审批少。
- **框架做模型层，循环自己写**：用 AI SDK 的 `generateText`（一步）或官方 SDK 调模型，循环、状态、审批自己写。这样多家模型的翻译和流式由框架负责，业务规则在你手里。
- **全部自己写**：Go 后端服务，一家模型，状态在 Postgres，审批走已有的工单系统。本课练习就是这种的骨架。

无论选哪种，有一条原则都成立：**工具的业务逻辑不要依赖框架。** 练习里 `shop` 的查询和退款是普通函数，`Tool` 只是包了一层。4.5 课同一个 `Shop` 类被三个框架共用，换框架只要换包装。更进一步，把工具放进 MCP 服务端（2.2、4.4 课），任何框架、任何语言都能用。这就是你的“逃生舱”：框架不合适了，换掉它不用重写业务。

## 7. 练习代码导读

`projects/29-no-framework/`：

| 文件 | 内容 |
|---|---|
| `types.go` | `Message`、`ToolCall`、`ToolResult`、`Model` 接口、`Tool`、`ArgError`、`Decode[T]` |
| `loop.go` | `Agent`、`Run`、上限、重试、`handleCalls`（未知工具、审批、`Done`）、`execute`（并发）、`runOne`（超时、panic） |
| `state.go` | `State`、`PendingCall`、`Decide`、`Undecided`、序列化 |
| `provider.go` | `AnthropicBody`、`OpenAIResponsesBody` |
| `util.go` | 参数指纹 |
| `agent_test.go` | 15 个测试 |

```
cd projects/29-no-framework
make test   # go vet + go test -race
```

## 8. 常见的坑

- **以为框架之间的“步数”是一回事。** 七个框架七种默认值、三种数法，见第 1 节。
- **自己写循环时没有上限。** `MaxSteps: 0` 表示不限，模型陷入循环时会一直花钱。永远设一个。
- **撞到上限时返回空字符串。** 和 AI SDK、Mastra 一样的问题。返回错误，或至少返回一个调用方必须检查的状态。
- **工具错误直接 `return err` 中止整个循环。** 大多数工具错误应该交给模型，让它换个参数或换个工具。只有“继续下去没有意义”的错误（`ctx` 取消、状态被篡改、预算用完）才中止。
- **重试所有模型错误。** 400 重试多少次都一样，还会浪费配额。只重试 429、5xx、网络错误。
- **工具结果按完成顺序写回。** 并发执行时完成顺序不确定，写回要按调用顺序，否则同样的输入每次 prompt 不一样，缓存命中率也会下降（1.5 课）。
- **审批界面展示的参数和执行的参数没有绑定。** 用指纹或签名。
- **以为记了 `Done` 就是恰好一次。** `Done` 没落盘时进程挂了，调用还会再执行。下游要用调用 ID 做幂等键。
- **工具不响应 `ctx`。** 超时和取消都靠它；不看 `ctx` 的工具没法被中断。
- **低估翻译层。** 两家 API 的工具结果格式就差这么多，还没算流式和推理内容。能用官方 SDK 就别手拼 JSON。
- **框架升级不重跑测试。** AI SDK 7 把 `usage` 改成了累计所有步，不会编译失败，但计费数字会变。

## 9. 练习

### 练习 1：读懂并跑通（必做）

- `make test`，15 个测试全部通过。
- 读 `TestMixedStepRunsSafeCallsOnceAndWaits`，回答：第二次 `Run`（审批前）为什么既不执行工具也不调模型？如果去掉 `Done`，第三次 `Run` 时会发生什么？
- 把 `TestMaxStepsIsAnErrorNotAnEmptyAnswer` 的 `MaxSteps` 改成 3，先预测模型调用次数和查询次数，再跑。
- 在第 1 节的表里，找出两个“设成同一个数字、模型调用次数却不同”的框架，说明原因。

### 练习 2：直接调 Responses API（必做）

不用任何 SDK，用 `net/http` 实现一个 `Model`：

```go
type ResponsesModel struct {
    BaseURL string // 例如 https://api.openai.com/v1
    APIKey  string
    Model   string
    Client  *http.Client
}
```

- 请求体用 `OpenAIResponsesBody`，加上 `model` 字段，POST 到 `BaseURL + "/responses"`。
- 写 `DecodeOpenAIResponse(raw []byte) (Response, error)`：`message` item 里 `output_text` 的文字拼起来；`function_call` item 变成 `ToolCall`（`arguments` 是字符串，要转成 `json.RawMessage`）；读 `usage.input_tokens`、`usage.output_tokens`；其他类型的 item 先忽略。
- 429、5xx、连接错误返回 `*RetryableError`；其他非 200 直接返回错误。
- 用 `httptest.NewServer` 写测试：第一次返回 429，第二次返回一个工具调用（前面带一个 `reasoning` item），第三次返回文字。断言最终回答、累计用量、请求次数、请求头里的 `Authorization`，以及第三次请求的 `input` 最后一项是 `function_call_output`。再写一个测试：服务端一直返回 400，`MaxRetries=3` 时只请求一次。
- 模型偶尔给出不是合法 JSON 的 `arguments`。解码时怎么处理，才能让循环把它当成参数错误交给模型，而不是整个请求失败？

### 练习 3：checkpoint 和幂等键（选做）

- 给 `Agent` 加 `Checkpoint func(*State) error`：在调用结果写进 `Done` 之后、tool 消息追加之后、最终回答之后各调用一次；返回错误就中止运行。
- 在 `runOne` 里把调用 ID 放进 `ctx`，提供 `CallID(ctx) string`，下游服务用它当幂等键。
- 写一个测试：工具执行了，但写 `Done` 的那次 checkpoint 失败（模拟进程挂了）；从“数据库”里最后一次保存的状态恢复，工具会再执行一次，但下游按幂等键去重，只扣一次款。
- 再写一个测试，断言一次“查询 + 回答”的运行里 checkpoint 被调用了几次、每次时对话里有几条消息。

## 10. 自测题

1. 第 1 节表里的七个框架，上限有哪三种数法？撞到上限有哪两种结束方式？
2. 框架替你做的工作里，哪一类是“写一次就不太变”的，哪一类是“跟着外部世界变”的？各举三个例子。
3. Anthropic 那篇文章对框架的主要担心是什么？它的建议是什么？
4. AI SDK 7 把结果上的 `usage` 改成累计所有步。这种改动为什么比改名更危险？
5. 练习的循环里，哪些错误交给模型，哪些错误中止运行？为什么这样分？
6. 为什么只重试 `*RetryableError`？谁来决定一个错误是不是可重试的？
7. 并发执行工具时，结果为什么要按调用顺序写回？
8. 参数指纹在哪两个地方检查？分别防什么？为什么这里不需要 HMAC 密钥，而 AI SDK 需要？
9. `Done` 能保证一个调用恰好执行一次吗？还缺什么？
10. Anthropic Messages 和 OpenAI Responses 的工具结果格式有哪些不同？
11. “框架做模型层，循环自己写”这种组合，框架负责什么、你负责什么？
12. 为什么说工具的业务逻辑不要依赖框架？怎么做到？

## 11. 自测题答案

1. 数模型调用（OpenAI Agents SDK、Eino、AI SDK、Mastra）、数工具轮（Genkit）、数 super-step（LangGraph）；Claude Agent SDK 数 turn 并把最后的纯文本回答也算一轮，可以看成第四种。结束方式：抛错（LangGraph、OpenAI、Eino、Genkit，Claude 以 `error_max_turns` 结束）和静默返回空回答（AI SDK、Mastra）。
2. 不太变的：工具循环和停止条件、错误交给模型、并发执行、重试、审批流程、状态序列化。跟着外部变的：多家模型的请求和响应格式、流式事件、推理内容的保留、前端协议、各家内置工具、MCP 协议版本。
3. 担心：抽象层遮住了底下的 prompt 和响应，调试困难；让人在简单方案就够时加复杂度；对底层的错误假设是常见的出错原因。建议：先直接用模型 API，很多模式几行代码就能实现；用框架就要弄懂底层代码；走向生产时不要犹豫去减少抽象层。
4. 改名会让代码编译失败或运行时报错，你一定会发现。语义变化不会报错，代码照常运行，只是数字变了（计费、预算判断都可能悄悄出错），只有测试或账单能发现。
5. 交给模型：工具返回错误、工具不存在、参数解码失败、工具 panic、工具超时、审批被拒绝。这些都是“模型换个做法可能就行”的错误。中止：`ctx` 取消、步数或预算用完、模型调用失败且不能再重试、状态被篡改。这些继续下去没有意义，或者继续会造成损害。
6. 有些错误重试多少次结果都一样（400 请求格式错误、401 鉴权失败），重试只会浪费时间和配额。是不是可重试取决于 HTTP 状态码和错误类型，这是 provider 相关的知识，由 provider 适配层判断并包成 `*RetryableError`，循环本身不需要知道。
7. 并发时完成顺序不确定。按完成顺序写回，同样的输入每次给模型的 prompt 都可能不同：行为不可复现，测试不稳定，prompt 缓存命中率也会下降。模型 API 也要求结果和调用对应。
8. 一处是 `Decide`：送来的指纹必须和待审批调用一致，防止“审批界面展示的是 A，批准却被用在 B 上”。另一处是恢复执行前：重新计算对话里那次调用的指纹并比对，防止批准之后存储里的参数被改。这里状态存在服务端，攻击者拿不到也改不了状态，指纹只是一致性检查。AI SDK 的标准用法里，消息历史由客户端保存并发回来，客户端可以同时改参数和指纹，所以要用只有服务端知道的密钥做 HMAC 签名。
9. 不能。`Done` 只在写进数据库后才生效；如果工具执行完、`Done` 落盘之前进程挂了，恢复时会再执行一次。还缺下游的幂等：把调用 ID 作为幂等键传给下游，由下游去重。
10. Anthropic 的工具结果是 role=user 消息里的 `tool_result` 块，用 `tool_use_id` 对应调用，有 `is_error` 字段；OpenAI Responses 的工具结果是独立的 `function_call_output` item，用 `call_id` 对应，没有错误标记字段。另外工具调用的参数，Anthropic 是对象，OpenAI 是 JSON 字符串。
11. 框架（或官方 SDK）负责：多家模型的请求和响应格式、流式事件、推理内容、重试的底层细节。你负责：循环、停止条件、错误怎么交给模型、审批、状态格式和持久化、幂等。
12. 换框架、或者框架升级出了问题时，业务逻辑不用重写；也方便在不同框架、不同语言之间共用。做法：工具的业务逻辑写成普通函数或类，框架的工具定义只做一层包装；更进一步，把工具放进 MCP 服务端。

## 12. 参考答案

### 练习 1

- 第二次 `Run` 时，最后一条消息是带工具调用的 assistant 消息，所以先处理这些调用：查询在 `Done` 里，直接用；退款在 `Pending` 里但还没有决定，所以 `waiting` 为 true，直接返回 `StopApproval`，不追加 tool 消息，也不进循环调模型。如果去掉 `Done`，第三次 `Run` 时查询会再执行一次（这个例子里查询没有副作用，但如果换成发邮件就重复了）。
- `MaxSteps=3`：模型调用 3 次，查询 3 次（脚本里正好有 3 个工具调用），然后返回 `ErrMaxSteps`。
- Eino 的 `MaxIterations` 和 Genkit 的 `WithMaxTurns`：都设成 2，Eino 调模型 2 次，Genkit 调 3 次。Eino 数模型调用；Genkit 数工具轮，第 1、2 轮工具都执行后，第 3 次调模型时它还要工具，才报超限。

### 练习 2

`responses_model.go`：

```go
package noframework

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// ResponsesModel 用 net/http 直接调 OpenAI Responses API，不用任何 SDK。
type ResponsesModel struct {
	BaseURL string // 例如 https://api.openai.com/v1
	APIKey  string
	Model   string
	Client  *http.Client
}

func (m *ResponsesModel) Generate(ctx context.Context, req Request) (Response, error) {
	body := OpenAIResponsesBody(req)
	body["model"] = m.Model
	b, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, m.BaseURL+"/responses", bytes.NewReader(b))
	if err != nil {
		return Response{}, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Authorization", "Bearer "+m.APIKey)
	client := m.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(hreq)
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err()
		}
		return Response{}, &RetryableError{err} // 连接层错误可以重试
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return Response{}, &RetryableError{err}
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return Response{}, &RetryableError{fmt.Errorf("status %d: %s", resp.StatusCode, raw)}
	}
	if resp.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("status %d: %s", resp.StatusCode, raw)
	}
	return DecodeOpenAIResponse(raw)
}

// DecodeOpenAIResponse 把 Responses API 的响应体翻译回我们自己的 Message。
func DecodeOpenAIResponse(raw []byte) (Response, error) {
	var body struct {
		Output []struct {
			Type      string `json:"type"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			Content   []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return Response{}, fmt.Errorf("decode response: %w", err)
	}
	var msg Message
	for _, item := range body.Output {
		switch item.Type {
		case "message":
			for _, c := range item.Content {
				if c.Type == "output_text" {
					msg.Text += c.Text
				}
			}
		case "function_call":
			args := json.RawMessage(item.Arguments)
			if !json.Valid(args) { // 模型偶尔给出坏 JSON：原样交给工具，让 Decode 报参数错误
				args, _ = json.Marshal(item.Arguments)
			}
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{ID: item.CallID, Name: item.Name, Args: args})
		}
		// reasoning 等其他类型这里忽略；要保留推理就得把原始 item 存进 Message，这正是框架帮你做的事之一
	}
	return Response{Message: msg, Usage: Usage{InputTokens: body.Usage.InputTokens, OutputTokens: body.Usage.OutputTokens}}, nil
}
```

`responses_model_test.go`：

```go
package noframework

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestResponsesModelEndToEnd(t *testing.T) {
	var n atomic.Int32
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" || r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "bad request", 400)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		bodies = append(bodies, body)
		switch n.Add(1) {
		case 1:
			http.Error(w, `{"error":"rate limited"}`, 429)
		case 2:
			w.Write([]byte(`{"output":[{"type":"reasoning","summary":[]},{"type":"function_call","call_id":"call_1","name":"lookup_order","arguments":"{\"orderId\":\"A1\"}"}],"usage":{"input_tokens":50,"output_tokens":12}}`))
		default:
			w.Write([]byte(`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"订单 A1 金额 120"}]}],"usage":{"input_tokens":80,"output_tokens":9}}`))
		}
	}))
	defer srv.Close()

	s := newShop()
	a := newAgent(&ResponsesModel{BaseURL: srv.URL, APIKey: "test-token", Model: "gpt-test"}, s)
	a.MaxRetries = 2
	a.Sleep = func(context.Context, time.Duration) error { return nil }
	r, err := a.Run(context.Background(), NewState("查 A1"))
	if err != nil || r.Text != "订单 A1 金额 120" {
		t.Fatal(err, r)
	}
	equal(t, r.Usage, Usage{130, 21})
	if n.Load() != 3 || bodies[0]["model"] != "gpt-test" || bodies[0]["instructions"] != "你是客服 agent" {
		t.Fatalf("n=%d body=%v", n.Load(), bodies[0])
	}
	last := bodies[2]["input"].([]any)
	equal(t, last[len(last)-1], map[string]any{"type": "function_call_output", "call_id": "call_1", "output": `{"orderId":"A1","amount":120}`})
}

func TestResponsesModelClientErrorIsNotRetried(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.Error(w, `{"error":"invalid tool schema"}`, 400)
	}))
	defer srv.Close()
	a := newAgent(&ResponsesModel{BaseURL: srv.URL, Model: "m"}, newShop())
	a.MaxRetries = 3
	_, err := a.Run(context.Background(), NewState("q"))
	var re *RetryableError
	if err == nil || errors.As(err, &re) || n.Load() != 1 {
		t.Fatalf("err=%v n=%d", err, n.Load())
	}
}

func TestDecodeBadArguments(t *testing.T) {
	r, err := DecodeOpenAIResponse([]byte(`{"output":[{"type":"function_call","call_id":"c","name":"lookup_order","arguments":"{\"orderId\": "}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode[map[string]string](r.Message.ToolCalls[0].Args); err == nil {
		t.Fatal("bad arguments should fail in Decode")
	}
}
```

坏 JSON 的处理：`arguments` 不是合法 JSON 时，把整个字符串用 `json.Marshal` 编码成一个 JSON 字符串（`"{\"orderId\": "`）放进 `Args`。这样 `Args` 本身是合法 JSON，后面拼请求体不会出错；工具里的 `Decode[T]` 把一个字符串解码成结构体时会失败，返回 `*ArgError`，循环把它作为参数错误交给模型。`TestDecodeBadArguments` 验证了这一点。

还有两处值得注意：`reasoning` 这类 item 这里直接丢掉了，真实使用推理模型时要把原始 item 保存下来、下一轮原样传回，这正是第 5 节说的翻译层工作量；`io.LimitReader` 限制响应体大小，防止异常响应把内存撑爆。

这段代码和测试在写课时的沙箱里跑通了（3 个测试，`-race -count=3`）。

### 练习 3

`idem.go`：

```go
package noframework

import "context"

type callIDKey struct{}

// CallID 取出当前工具调用的 ID。下游服务（支付、发邮件）拿它当幂等键。
func CallID(ctx context.Context) string {
	id, _ := ctx.Value(callIDKey{}).(string)
	return id
}
```

`loop.go` 的改动（`diff` 输出，`>` 开头的是新增行）：

```
66a67,70
> 
> 	// Checkpoint 在每个调用结果写进 Done 之后、每一步结束之后调用，用来把 State 写进数据库。
> 	// 返回错误会中止运行。
> 	Checkpoint func(*State) error
134a139,141
> 			if err := a.checkpoint(st); err != nil {
> 				return result("", ""), err
> 			}
154a162,168
> func (a *Agent) checkpoint(st *State) error {
> 	if a.Checkpoint == nil {
> 		return nil
> 	}
> 	return a.Checkpoint(st)
> }
> 
250a265,267
> 	if err := a.checkpoint(st); err != nil {
> 		return false, err
> 	}
261a279,281
> 	if err := a.checkpoint(st); err != nil {
> 		return false, err
> 	}
288a309
> 	ctx = context.WithValue(ctx, callIDKey{}, c.ID)
```

`idem_test.go`：

```go
package noframework

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

// payments 是下游支付服务：按幂等键去重，同一个键只扣一次款。
type payments struct {
	mu   sync.Mutex
	seen map[string]bool
	n    int
}

func (p *payments) charge(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seen[key] {
		return
	}
	p.seen[key] = true
	p.n++
}

func TestIdempotencyKeyCoversCrashBeforeCheckpoint(t *testing.T) {
	pay := &payments{seen: map[string]bool{}}
	tools := []Tool{{
		Spec: ToolSpec{Name: "charge"},
		Run: func(ctx context.Context, _ json.RawMessage) (string, error) {
			pay.charge(CallID(ctx))
			return "ok", nil
		},
	}}
	var db []byte // “数据库”里最后一次保存的状态
	save := func(st *State) error { b, err := st.Marshal(); db = b; return err }

	st := NewState("扣款")
	save(st)
	// 第一次：工具执行了，但写 Done 的那次 checkpoint 失败（进程在写库前挂了）
	crash := errors.New("crash")
	a := &Agent{Model: &scripted{turns: []turn{call("c1", "charge", `{}`)}}, Tools: tools, MaxSteps: 5,
		Checkpoint: func(*State) error { return crash }}
	if _, err := a.Run(context.Background(), st); !errors.Is(err, crash) {
		t.Fatal(err)
	}
	// 进程挂了：数据库里有模型给出的调用，但没有 c1 的结果
	st.Done = nil
	save(st)

	restored, _ := UnmarshalState(db)
	b := &Agent{Model: &scripted{turns: []turn{say("扣好了")}}, Tools: tools, MaxSteps: 5, Checkpoint: save}
	r, err := b.Run(context.Background(), restored)
	if err != nil || r.Text != "扣好了" {
		t.Fatal(err, r)
	}
	if pay.n != 1 {
		t.Fatalf("charged %d times", pay.n) // 工具执行了两次，但幂等键让下游只扣一次
	}
}

func TestCheckpointCalledAfterEachStep(t *testing.T) {
	var saved []int
	s := newShop()
	a := newAgent(&scripted{turns: []turn{call("c1", "lookup_order", `{"orderId":"A1"}`), say("ok")}}, s)
	a.Checkpoint = func(st *State) error { saved = append(saved, len(st.Messages)); return nil }
	if _, err := a.Run(context.Background(), NewState("q")); err != nil {
		t.Fatal(err)
	}
	equal(t, saved, []int{2, 3, 4}) // Done 写入后、tool 消息追加后、最终回答后
}
```

要点：

- 三个 checkpoint 位置对应三种“值得落盘”的时刻：副作用发生后（`Done` 更新）、一步完成后、运行结束后。第二个测试断言调用了 3 次，每次对话里分别有 2、3、4 条消息。
- 第一个测试里工具执行了两次（第一次 checkpoint 失败，恢复后又执行一次），但支付服务按调用 ID 去重，只扣一次款。这说明 `Done` 和幂等键是互补的：`Done` 减少重复发起，幂等键保证重复发起也不会重复生效。
- 调用 ID 由模型生成，同一个对话里唯一，但不同对话之间可能重复（有的模型给的是 `call_1` 这种短 ID）。生产里幂等键最好再加上对话 ID 或运行 ID。

这段代码和测试在写课时的沙箱里跑通了（2 个测试）。

## 完成标准

- `make test` 通过，15 个测试全部通过，`-race` 无报告。
- 能说出第 1 节表里至少五个框架的上限参数、默认值、数法和结束方式。
- 能区分框架替你做的两类工作，并说出哪一类自己写最容易低估。
- 能说清楚手写循环里哪些错误交给模型、哪些中止运行，以及为什么。
- 能解释参数指纹、`Done`、幂等键各自防什么，以及它们为什么缺一不可。
- 练习 2 完成：不用 SDK 直接调 Responses API，可重试和不可重试的错误分开处理。
- 面对一个具体项目，能按第 6 节的问题说出用不用框架、用哪一层，并给出理由。
