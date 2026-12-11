<div align="center">

<img src="docs/hero-mono.webp" alt="AI Agent 全栈学习路线" width="100%" />

# AI Agent 全栈开发路线

**从并发基础到生产上线：一份能跑、能测、每天更新的 AI Agent 工程师学习路线。**

用 Go / TypeScript 写 Agent 运行时，用 Python 读懂模型生态。<br/>
每一课都有课件、可运行练习、测试和参考答案。

[![Progress](https://img.shields.io/badge/progress-20%2F84-111111?style=flat-square)](ROADMAP.md)
[![CI](https://github.com/Duang777/ai-agent-fullstack-roadmap/actions/workflows/ci.yml/badge.svg)](https://github.com/Duang777/ai-agent-fullstack-roadmap/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.23+-111111?style=flat-square&logo=go&logoColor=white)](projects/00-stream-proxy)
[![TypeScript](https://img.shields.io/badge/TypeScript-strict-111111?style=flat-square&logo=typescript&logoColor=white)](projects/01-ts-agent-core)
[![Python](https://img.shields.io/badge/Python-3.12+-111111?style=flat-square&logo=python&logoColor=white)](notes/00-foundations/03-python.md)
[![License](https://img.shields.io/badge/license-MIT%20%2B%20CC%20BY--NC--SA-111111?style=flat-square)](#许可证)
[![Last commit](https://img.shields.io/github/last-commit/Duang777/ai-agent-fullstack-roadmap?style=flat-square&color=111111)](https://github.com/Duang777/ai-agent-fullstack-roadmap/commits/main)
[![Stars](https://img.shields.io/github/stars/Duang777/ai-agent-fullstack-roadmap?style=flat-square&color=111111)](https://github.com/Duang777/ai-agent-fullstack-roadmap/stargazers)

[**在线主页**](https://duang777.github.io/ai-agent-fullstack-roadmap/) · [**完整路线图**](ROADMAP.md) · [**每日日志**](logs/) · [**课件**](notes/)

</div>

---

## 为什么有这个仓库

市面上的 Agent 教程大多停在“调一下 API、套一个框架”。真正把 Agent 做进生产，难点在别处：

- 用户关掉页面，**上游模型调用和工具有没有真的停下来**？
- 三个工具并行，一个卡住 5 秒，**整轮会不会被拖死**？
- 模型给的 JSON 参数是错的，**程序崩溃还是把错误回传给模型自我修正**？
- 怎么证明 Agent“做完了”，而不是“说做完了”？

这个仓库按工程师的视角，把这些问题拆成 84 个知识点、14 个模块，外加一条贯穿全程的主线项目，**每个知识点都要求有代码、有测试、能跑通**才算完成。

## 特点

| | |
|---|---|
| **代码先行** | 每课配一个可运行目录，`go test -race` / `vitest` / `pytest` 全绿才勾选 |
| **三语对照** | 同一个问题（并行工具、超时、取消、流式）分别用 Go、TS、Python 实现并对比 |
| **逐行讲解** | 课件里每段核心代码后都有逐行解读、设计取舍和常见坑 |
| **附参考答案** | 每课都有练习、自测题、参考实现和详细解释 |
| **公开进度** | 每天一份日志，ROADMAP 勾选即进度，主页同步展示 |

## 课程进度

### 00 · 基础功底

| # | 主题 | 核心内容 | 课件 | 练习 | 状态 |
|---|---|---|---|---|---|
| 0.1 | Go 基础与并发 | 模块、错误处理、接口、JSON、表驱动测试；goroutine、channel、context、errgroup、可取消 SSE | [课件](notes/00-foundations/01-go.md) | [`00-stream-proxy`](projects/00-stream-proxy) | ✅ 完成 |
| 0.2 | TypeScript | 可辨识联合、Zod、AsyncGenerator、AbortController | [课件](notes/00-foundations/02-typescript.md) | [`01-ts-agent-core`](projects/01-ts-agent-core) | ✅ 完成 |
| 0.3 | Python | uv、Pydantic、asyncio TaskGroup、异步生成器 | [课件](notes/00-foundations/03-python.md) | [`02-py-agent-core`](projects/02-py-agent-core) | ✅ 完成 |
| 0.4 | 流式协议 | HTTP 分块与 Flush、SSE 解析器、断线续传、中间层缓冲、WebSocket 双向打断 | [课件](notes/00-foundations/04-streaming.md) | [`03-streaming`](projects/03-streaming) | ✅ 完成 |
| 0.5 | 工程基础 | Git 工作流、Linux 信号与排查、多阶段 Docker、健康检查、优雅退出、CI | [课件](notes/00-foundations/05-engineering.md) | [`04-ship`](projects/04-ship) | ✅ 完成 |
| 0.6 | 数据库与缓存 | Postgres 建模、索引与键集分页、隔离级别与写偏斜、幂等键、SKIP LOCKED 队列、迁移；Redis 缓存与限流 | [课件](notes/00-foundations/06-database-cache.md) | [`05-store`](projects/05-store) | ✅ 完成 |

### 01 · LLM 原理与使用

| # | 主题 | 核心内容 | 课件 | 练习 | 状态 |
|---|---|---|---|---|---|
| 1.1 | Transformer、Tokenizer、采样 | 字节级 BPE、流式 UTF-8 解码、注意力与因果掩码、KV Cache、temperature / top-p / min-p / 惩罚、API 采样参数现状 | [课件](notes/01-llm/01-transformer-tokenizer-sampling.md) | [`06-llm-basics`](projects/06-llm-basics) | ✅ 完成 |
| 1.2 | 主流模型 API | OpenAI Responses、Anthropic Messages、Gemini Interactions 的消息结构、工具调用、流式事件、用量口径；推理块回传；同家无损、跨家降级的 Go 统一客户端与工具循环 | [课件](notes/01-llm/02-mainstream-apis.md) | [`07-llm-api`](projects/07-llm-api) | ✅ 完成 |
| 1.3 | 结构化输出 | 提示词 / JSON mode / strict 三个层次；约束解码原理与手写前缀检查器；分布扭曲与字段顺序；三家 schema 子集、规则检查与转换；校验驱动的重试循环 | [课件](notes/01-llm/03-structured-output.md) | [`08-structured-output`](projects/08-structured-output) | ✅ 完成 |
| 1.4 | 推理模型 | 推理 token 的四个特点；三家 effort / thinking / thinking_level 的写法与 400 组合；用量口径与两种截断；思考块签名绑定模型与前缀、只追加不修改；逐级升级、多数投票与“每个正确答案的 token” | [课件](notes/01-llm/04-reasoning-models.md) | [`09-reasoning`](projects/09-reasoning) | ✅ 完成 |
| 1.5 | Prompt Caching | KV 前缀复用与累计哈希；Anthropic 自动缓存 / 显式断点 / 20 块回看、OpenAI implicit 与 explicit、Gemini 隐式与 cachedContents；读写倍率统一、最小长度盈亏平衡、TTL 选择；按变化频率放断点、只追加不修改、分叉诊断 | [课件](notes/01-llm/05-prompt-caching.md) | [`10-prompt-cache`](projects/10-prompt-cache) | ✅ 完成 |
| 1.6 | 上下文工程 | 什么算进窗口与超窗口的两种结果；长度退化与位置效应、全塞与检索的取舍；预算内组装、去重、稳定在前、工具输出保留头尾；清理 / 笔记 / 压缩与缓存的权衡；提示词结构与回归评测 | [课件](notes/01-llm/06-context-engineering.md) | [`11-context`](projects/11-context) | ✅ 完成 |

### 02 · 工具调用与协议

| # | 主题 | 核心内容 | 课件 | 练习 | 状态 |
|---|---|---|---|---|---|
| 2.1 | Function Calling / Tool Use | 五步流程；两家的定义、调用与结果格式（arguments 字符串 vs input 对象、call_id vs tool_use_id）；strict 与 tool_choice；并行调用的回传规则；只读并发、去重、副作用串行失败即停；错误变结果；流式参数按 index 拼接；工具设计 | [课件](notes/02-tools/01-function-calling.md) | [`12-tools`](projects/12-tools) | ✅ 完成 |
| 2.2 | MCP（Model Context Protocol） | Host / Client / Server 与 Function Calling 的分工；Tools / Resources / Prompts 由谁控制；2026-07-28 无状态设计（每请求 `_meta`、`server/discover`、显式句柄）；协议错误 vs 工具执行错误；多轮请求与 requestState 签名；stdio 与 Streamable HTTP（镜像头、Origin）；多 Server 聚合与安全 | [课件](notes/02-tools/02-mcp.md) | [`13-mcp`](projects/13-mcp) | ✅ 完成 |
| 2.3 | A2A（Agent-to-Agent）协议 | 与 MCP、Function Calling 的分层；Agent Card 发现与接口选择；任务状态机（终态 / 中断态）；contextId 与 taskId 规则、input-required 多轮；messageId 幂等；阻塞、returnImmediately、SSE 流、推送；版本头；把远程 Agent 包装成工具 | [课件](notes/02-tools/03-a2a.md) | [`14-a2a`](projects/14-a2a) | ✅ 完成 |
| 2.4 | Computer Use / Browser Use 代理 | API、可访问性树、截图坐标、代码执行四条路线的取舍；三家接口（Anthropic 工具集、OpenAI computer_call、Gemini computer_use）；截图缩放与坐标换算；批量动作顺序执行与中止；每个动作执行前检查（布局移动）；网址白名单与隐藏文字注入；元素引用生命周期；截图历史修剪与缓存；步数上限与结果核验 | [课件](notes/02-tools/04-computer-use.md) | [`15-computer-use`](projects/15-computer-use) | ✅ 完成 |
| 2.5 | Code Execution 沙箱（E2B、Docker、gVisor） | 三家自带代码执行（Anthropic code_execution、OpenAI code_interpreter、Gemini code_execution）与 E2B 的取舍；威胁模型；进程、容器、gVisor、微虚拟机四层隔离；加固 docker run 与危险参数；出站白名单规则；进程组超时、环境变量白名单、CPU / 文件大小限制与 set -e；输出保留头尾、产物只收普通文件；代码错误与环境失败分开回给模型；沙箱续期、暂停与销毁 | [课件](notes/02-tools/05-code-sandbox.md) | [`16-sandbox`](projects/16-sandbox) | ✅ 完成 |

### 03 · Agent 架构

| # | 主题 | 核心内容 | 课件 | 练习 | 状态 |
|---|---|---|---|---|---|
| 3.1 | ReAct、Plan-and-Execute、Reflexion | Workflow 与 Agent 的区分；ReAct 循环（取消、调用与结果配对、工具错误变观察、步数上限）与文本格式的坑；Plan-and-Solve、ReWOO 的 #E 引用、LLMCompiler 并行；计划校验、按依赖分波、失败重规划不重跑；Reflexion 的反思记忆与评估信号；三种模式的取舍与组合 | [课件](notes/03-agents/01-react-plan-reflexion.md) | [`17-patterns`](projects/17-patterns) | ✅ 完成 |
| 3.2 | Agent Loop 设计：停止条件、预算、重试 | Anthropic stop_reason 与 OpenAI incomplete_details 归一成 7 种；截断续写与半截工具调用、pause_turn 原样发回、拒绝与窗口满；步数 / 工具次数 / token / 费用 / 墙钟五维预算、整数计费、收尾调用；可重试错误分类与额度类 429、全抖动退避、retry-after 下限、总等待上限、SDK 重试叠加；工具超时 | [课件](notes/03-agents/02-agent-loop.md) | [`18-loop`](projects/18-loop) | ✅ 完成 |
| 3.3 | 多智能体：Supervisor、Handoff、Swarm | 何时值得用多智能体（约 15 倍 token、Anthropic 研究系统 +90.2%）；agents as tools：上下文隔离、任务描述四要素、禁止转交、嵌套深度、并行子 agent；Handoff：transfer_to_ 工具、历史过滤 remove_all_tools、只认第一个转交、来回转交上限；Swarm 活跃 agent 跨轮保留；共享预算与按 agent 记账 | [课件](notes/03-agents/03-multi-agent.md) | [`19-multiagent`](projects/19-multiagent) | ✅ 完成 |
| 3.4 | 长任务 Agent：检查点、可恢复执行、Human-in-the-loop | 三种“长”：进程崩溃、等人、跨上下文窗口；检查点存什么、何时存、seq 乐观锁与认领；三个崩溃时刻与账本 + 幂等键；LangGraph interrupt / OpenAI needs_approval + RunState / Genkit Go 1.14 可恢复工具；fail closed、拒绝即工具结果、部分决定、过期按拒绝、版本；Anthropic 进度文件 + JSON 功能清单 | [课件](notes/03-agents/04-long-running.md) | [`20-longrun`](projects/20-longrun) | 📖 学习中 |
| 3.5 | Agent 状态与数据模型：会话、消息、run、step、工具调用，事件溯源与完整重放 | 消息数组、快照、事件日志三种存法；会话 / run / step / 工具调用 / 消息的划分，消息由事件推出（加密 reasoning 例外）；只追加事件流与 expect 乐观锁、UNIQUE(run_id, seq)；tool_started / tool_finished 与幂等键；投影、全局位置追赶、读自己的写；快照即缓存；upcasting 读时升级；录像替身完整重放与请求指纹分叉检测，对比 LangGraph replay；OpenAI Conversations / previous_response_id / store:false 与 LangGraph checkpoints + writes、DeltaChannel；Postgres 表结构与删除策略 | [课件](notes/03-agents/05-agent-state.md) | [`21-state`](projects/21-state) | 📖 学习中 |
| 3.6 | Coding Agent 架构（Claude Code / Codex / SWE-agent 拆解） | agentic harness：收集上下文、行动、验证；Claude Code 五类工具、Edit 三条检查、每命令独立进程、文件检查点、权限模式、按需加载；Codex 的 instructions / tools / input、AGENTS.md 分层 32 KiB、只沙箱 shell、无状态与 ZDR、精确前缀与 cache miss、追加而非修改、compaction；SWE-agent ACI 与消融（100 行窗口、50 条上限、linter、最近 5 条观察）；mini-swe-agent 只用 bash 的反转；编辑格式取舍、权限判断顺序、折叠与缓存冲突、harness 强制验证 | [课件](notes/03-agents/06-coding-agent.md) | [`22-coding`](projects/22-coding) | 📖 学习中 |
| 3.7 | Deep Research Agent 架构 | 静态检索 vs 多步动态搜索；Anthropic Research：主研究员 + 并行子代理 + CitationAgent、计划存 Memory、token 用量解释 80% 差异、按复杂度分配预算、先宽后窄、LLM 评委五项细则、断点恢复与彩虹部署；OpenAI 专用模型 2026-07-23 关闭，现用推理模型 + web_search + 后台模式；Gemini Deep Research agent：后台执行、流式续传、协作式计划；压缩与工件引用、缺口驱动迭代、引用核对、注入隔离 | [课件](notes/03-agents/07-deep-research.md) | [`23-research`](projects/23-research) | 📖 学习中 |

### 04 · 框架与 SDK

| # | 主题 | 核心内容 | 课件 | 练习 | 状态 |
|---|---|---|---|---|---|
| 4.1 | LangGraph（状态图、持久化、interrupt） | 通道与 reducer（覆盖、追加、add_messages、Overwrite）；节点、静态边、条件边、Send 扇出、Command；Pregel super-step（并行看同一快照、步末合并、LastValue 冲突、递归上限）；checkpointer 与 store、每步一个 checkpoint、pending writes、四种继续方式、三种 durability 与首个 checkpoint；interrupt 的抛出 + 从头重跑 + 按序号匹配及四条规则、按 ID 恢复多个 interrupt；time travel、update_state、图迁移；节点 / task / 子图的划分 | [课件](notes/04-frameworks/01-langgraph.md) | [`24-langgraph`](projects/24-langgraph) | 📖 学习中 |
| 4.2 | OpenAI Agents SDK | Runner 循环与最终输出判定、max_turns 与错误处理器；工具并发与限流、tool_use_behavior、找不到工具的两种行为；handoff 即工具（on_handoff、input_type、input_filter、只取第一个）与 agent-as-tool；输入 / 输出 / 工具 guardrail 的边界、并行与阻塞模式、输出 tripwire 与 session；needs_approval、回调 fail closed、RunState 序列化恢复、sticky 决定的作用范围、部分决定、服务端审批与防重放、批准不等于恰好一次；Session 与四种记忆策略 | [课件](notes/04-frameworks/02-openai-agents-sdk.md) | [`25-agents-sdk`](projects/25-agents-sdk) | 📖 学习中 |
| 4.3 | Claude Agent SDK | Claude Code 当库用（一个会话一个子进程）；agent 循环与五种消息、max_turns 算上最后一轮、预算会超出一次响应、结果 subtype；只读工具并发、进程内 MCP 自定义工具；六步权限判定（hooks → deny → ask → 模式 → allow → canUseTool）、六种权限模式、规则语法陷阱（allow 通配要锚定、Edit(path) 管所有写文件工具、按写法匹配）、canUseTool 被绕过；canUseTool 改参数与批准并记住；hooks 的 matcher、并行与最严格胜出、失败默认放行与 onFailure、defer 挂起与 resume；子 agent 的上下文隔离、深度 / 并发 / 预算上限、权限模式继承；会话 continue / resume / fork、SessionStore、文件 checkpoint、自动压缩 | [课件](notes/04-frameworks/03-claude-agent-sdk.md) | [`26-claude-agent-sdk`](projects/26-claude-agent-sdk) | 📖 学习中 |
| 4.4 | Go 生态：Eino、Genkit Go、官方 MCP Go SDK | 用真库（Eino v0.9.23、Genkit Go v1.14.0、MCP Go SDK v1.8.0）：Eino 组件接口与 ToolCallingChatModel、compose.Graph 的类型检查和局部状态、四种流范式与自动 concat、Graph 包成工具；ADK ChatModelAgent + Runner（MaxIterations 数模型调用、默认并行工具、未知工具默认失败）、工具中断 / 恢复 / 不是目标时再中断、CheckPointStore 与跨实例恢复；Genkit 的 action 注册、工具循环与 maxTurns 数工具轮、tool.Fail 与普通错误、可恢复工具的 Restart / Respond、flow；MCP Go SDK 的版本协商与 server/discover、类型化工具的 schema 推断与先校验后执行、工具错误与协议错误、MRTR；把 MCP 工具接进 Eino 和 Genkit | [课件](notes/04-frameworks/04-go-ecosystem.md) | [`27-go-ecosystem`](projects/27-go-ecosystem) | 📖 学习中 |
| 4.5 | TS 生态：Vercel AI SDK、Mastra、OpenAI Agents SDK (JS) | 用真库（ai 7.0.183、@mastra/core 1.86.0、@openai/agents 0.22.0）：AI SDK 7 的改名清单；ToolLoopAgent 与 generateText 的默认步数（20 与 1）、isStepCount 与 stoppedBy、工具抛错 / 不存在 / 参数错误都交给模型、并发与流式事件；toolApproval 的两次调用、状态即消息历史、客户端篡改审批与 HMAC 签名；Mastra 直接用 AI SDK 模型、默认 maxSteps 5、requireApproval 与 suspend()、storage 快照与跨实例恢复、workflow 的 branch 与步骤级 suspend / resume；OpenAI Agents JS 的 Model 接口、maxTurns 抛错、工具错误默认文案、toolNotFoundBehavior、needsApproval 与 RunState；同一个上限三种结束方式 | [课件](notes/04-frameworks/05-ts-ecosystem.md) | [`28-ts-ecosystem`](projects/28-ts-ecosystem) | 📖 学习中 |
| 4.6 | 框架取舍：何时不用框架 | 七个框架的上限默认值、数法与结束方式汇总；框架替你做的两类工作（循环本身 vs 跟着外部变的 provider 翻译、流式、推理内容、前端协议、持久化）；框架的代价（抽象遮住 prompt、默认值与语义随版本变、状态格式被框架定义、依赖体积）；纯标准库手写循环：上限返回错误、错误交给模型、并发与按序写回、只重试可重试错误、可序列化 State、参数指纹绑定审批、Done 防重复执行与幂等键；Anthropic 与 OpenAI Responses 的请求格式差异；决策清单与“工具不依赖框架” | [课件](notes/04-frameworks/06-no-framework.md) | [`29-no-framework`](projects/29-no-framework) | 📖 学习中 |

### 05 · 记忆与检索

| # | 主题 | 核心内容 | 课件 | 练习 | 状态 |
|---|---|---|---|---|---|
| 5.1 | Embedding 与向量库：pgvector、Qdrant、Milvus | OpenAI text-embedding-3 与 gemini-embedding-2 的维数、归一化、任务前缀、空间不兼容；三种距离与归一化后排序一致、`<#>` 是负内积；Matryoshka 截断要重新归一化；精确 top-k 与 Recall@k；手写 HNSW（分层、m / ef_construction / ef_search）对照 pgvector 实测召回；过滤后只返回 4 条与 iterative scan、部分索引、分区、多租户；ORDER BY 表达式用不上索引；vector / halfvec 存储与 2,000 维索引上限；int8 与二值量化加精排；零向量不进余弦索引；pgvector、Qdrant、Milvus 取舍 | [课件](notes/05-memory/01-embedding-vector-db.md) | [`30-embedding`](projects/30-embedding) | 📖 学习中 |
| 5.2 | 分块、混合检索（BM25 + 向量）、Rerank | 固定长度 / 递归 / 按标题分块与偏移；拼标题路径的低成本 Contextual Retrieval；手写 BM25（IDF、k1 饱和、b 长度惩罚）与中文 bigram、编号保持完整；BM25 与向量的盲区实测（编号类 vs 换说法类）；RRF、带权重 RRF、原始分数相加的错误与 min-max；Recall@k 与 MRR；交叉编码器重排与“只能在候选里挑”；Cohere / Voyage 重排；Postgres 不切中文、拆开编号、ts_rank 没有 IDF、一条 SQL 的 RRF；Anthropic 实验结论 | [课件](notes/05-memory/02-chunking-hybrid-rerank.md) | [`31-hybrid`](projects/31-hybrid) | 📖 学习中 |
| 5.3 | GraphRAG / Agentic RAG | 普通 RAG 在多跳和全局问题上的失败实测；实体图（关系带出处）、手写 Louvain 层次社区与模块度；Global search（社区报告 map-reduce）与 Local search（沿图扩展）；GraphRAG 的成本与维护模式现状；检索当工具的多轮 Agent：问题分解、查询改写、证据链判断、预算与去重；宽松判断停早、改写带偏两种失败 | [课件](notes/05-memory/03-graphrag-agentic-rag.md) | [`32-graphrag`](projects/32-graphrag) | 📖 学习中 |
| 5.4 | Agent 记忆：短期 / 长期 / 情景记忆、上下文压缩 | 按官方文档实现 Anthropic memory 工具处理器（六个命令、目录穿越防护、脱敏、大小上限）；只追加的记忆答出旧值 vs 按键更新保留历史；Generative Agents 检索（新近度、重要性、相关性）与遗忘、反思；MemGPT 式上下文队列（内存压力提醒、驱逐、递归摘要、回忆存储）；热路径与后台写入 | [课件](notes/05-memory/04-agent-memory.md) | [`33-memory`](projects/33-memory) | 📖 学习中 |

### 全部模块

四个阶段：**A 打地基** → **B 能做出来** → **C 上生产** → **D 深入与实战**。阶段 C 是 Demo 和生产系统的分水岭：Eval 回答“有多准”，Tracing 回答“哪里坏了”，高可用回答“挂了怎么办”，性能与成本回答“为什么慢、为什么贵”。

| 阶段 | 模块 | 内容 | 进度 |
|---|---|---|---|
| A | 00 基础功底 | Go / TS / Python、流式协议、工程基础、数据库与缓存 | `██████` 6/6 |
| A | 01 LLM 原理与使用 | Transformer、主流 API、结构化输出、推理模型、Prompt Caching | `██████` 6/6 |
| A | 02 工具调用与协议 | Function Calling、MCP、A2A、Computer Use、代码沙箱 | `█████` 5/5 |
| B | 03 Agent 架构 | ReAct、Agent Loop、多智能体、长任务、状态与数据模型、Coding / Deep Research Agent | `███░░░░` 3/7 |
| B | 04 框架与 SDK | LangGraph、OpenAI / Claude Agent SDK、Eino、Vercel AI SDK、Mastra | `░░░░░░` 0/6（4.1–4.6 学习中） |
| B | 05 记忆与检索 | 向量库、混合检索、Rerank、GraphRAG、记忆、检索评测 | `░░░░░` 0/5（5.1–5.4 学习中） |
| C | 06 评测体系 | 测试工程、任务集构造、pass^k、LLM-as-Judge 校准、SWE-bench / τ²-bench、CI 门禁、模型版本迁移、A/B | `░░░░░░░░░` 0/9 |
| C | 07 可观测性 | OpenTelemetry GenAI、Langfuse、TTFT / P99 / 成本指标、会话回放、SLO | `░░░░░` 0/5 |
| C | 08 高可用与可靠性 | 超时重试幂等、熔断限流、多供应商容灾、Temporal 断点恢复、后台任务、故障演练 | `░░░░░░░` 0/7 |
| C | 09 高性能与成本 | 首 token 延迟、缓存、压测与 pprof、vLLM / SGLang、模型路由、成本治理 | `░░░░░░` 0/6 |
| C | 10 安全与治理 | Prompt Injection、权限沙箱、身份凭证与多租户、Guardrails、Reward Hacking、PII 与审计、内容安全合规 | `░░░░░░░` 0/7 |
| C | 11 工程化与部署 | Go / Node 服务、流式前端、模型网关、K8s、Prompt 版本化、灰度回滚 | `░░░░░░` 0/6 |
| D | 12 模型侧前沿 | LoRA、DPO / GRPO、Agentic RL、合成数据、量化部署 | `░░░░` 0/4 |
| D | 13 项目实战 | MCP 助理、生产级 RAG、Coding Agent、高可用网关、上线运营 | `░░░░░` 0/5 |

**主线项目 `agent-platform`**：以 0.5 的 `04-ship` 为起点，每个模块结束时给同一个系统加一层（模型接入 → 工具 → Agent Loop → RAG → Eval → Tracing → 容灾 → 压测 → 安全 → 上线），最后真实部署并写事故复盘。详见 [ROADMAP](ROADMAP.md#主线项目agent-platform)。

完整清单和**生产就绪检查清单**见 [ROADMAP.md](ROADMAP.md)。

## 快速开始

```bash
git clone https://github.com/Duang777/ai-agent-fullstack-roadmap.git
cd ai-agent-fullstack-roadmap
```

运行任意一课的练习：

```bash
# 0.1 Go
cd projects/00-stream-proxy && go test -race -count=1 ./...

# 0.2 TypeScript
cd projects/01-ts-agent-core && npm install && npm run typecheck && npm test

# 0.4 流式协议
cd projects/02-py-agent-core && uv sync && uv run pytest -q   # 0.3 Python
cd projects/03-streaming && npm install && npm run typecheck && npm test

# 0.5 工程基础
cd projects/04-ship && make test        # 有 Docker 的话再 make docker-build docker-run

# 0.6 数据库与缓存（需要 Docker 起 Postgres + Redis）
cd projects/05-store && make up && make test

# 1.1 Transformer、Tokenizer、采样
cd projects/06-llm-basics && make test   # make tokens 用 tiktoken 对比真实分词器

# 1.2 主流模型 API
cd projects/07-llm-api && make test     # go run ./cmd/chat -p anthropic -m <模型> "..." 用真实 Key 试

# 1.3 结构化输出
cd projects/08-structured-output && make test

# 1.4 推理模型
cd projects/09-reasoning && make test

# 1.5 Prompt Caching
cd projects/10-prompt-cache && make test

# 1.6 上下文工程
cd projects/11-context && make test

# 2.1 Function Calling
cd projects/12-tools && make test

# 2.2 MCP
cd projects/13-mcp && make test

# 2.3 A2A
cd projects/14-a2a && make test

# 2.4 Computer Use
cd projects/15-computer-use && make test

# 2.5 代码执行沙箱
cd projects/16-sandbox && make test

# 3.1 ReAct / Plan-and-Execute / Reflexion
cd projects/17-patterns && make test

# 3.2 Agent Loop：停止条件、预算、重试
cd projects/18-loop && make test

# 3.3 多智能体：Supervisor、Handoff、Swarm
cd projects/19-multiagent && make test

# 3.4 长任务 Agent：检查点、可恢复执行、Human-in-the-loop
cd projects/20-longrun && make test

# 3.5 Agent 状态与数据模型：事件溯源与完整重放
cd projects/21-state && make test

# 3.6 Coding Agent 架构：拆解 Claude Code、Codex、SWE-agent
cd projects/22-coding && make test

# 3.7 Deep Research Agent 架构：拆解 Anthropic Research、OpenAI、Gemini
cd projects/23-research && make test

# 4.1 LangGraph：状态图、持久化与 interrupt（Go 重写运行时核心）
cd projects/24-langgraph && make test

# 4.2 OpenAI Agents SDK：Runner 循环、handoff、guardrail 与 RunState（Go 重写核心）
cd projects/25-agents-sdk && make test

# 4.3 Claude Agent SDK：agent 循环、六步权限、hooks、子 agent 与会话（Go 重写核心）
cd projects/26-claude-agent-sdk && make test

# 4.4 Go 生态：Eino、Genkit Go 与官方 MCP Go SDK（真实依赖，需要 Go 1.25+）
cd projects/27-go-ecosystem && make test

# 4.5 TS 生态：Vercel AI SDK、Mastra 与 OpenAI Agents SDK JS（真实依赖，需要 Node 22+）
cd projects/28-ts-ecosystem && npm install && npm run typecheck && npm test

# 4.6 框架取舍：不用框架手写工具循环（纯标准库）
cd projects/29-no-framework && make test

# 5.1 Embedding 与向量库（pgvector 测试需要 DATABASE_URL，没有就跳过）
docker run -d -e POSTGRES_PASSWORD=postgres -p 5432:5432 pgvector/pgvector:pg17
cd projects/30-embedding && DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable make test

# 5.2 分块、混合检索与 Rerank（Postgres 测试同样需要 DATABASE_URL）
cd projects/31-hybrid && make test

# 5.3 GraphRAG 与 Agentic RAG（纯 Go，无外部依赖）
cd projects/32-graphrag && make test

# 5.4 Agent 记忆（纯 Go，无外部依赖）
cd projects/33-memory && make test
```

推荐学习方式：先读课件 → 关掉参考答案自己写练习 → 跑测试 → 再对照参考实现。

## 仓库结构

```
.
├── ROADMAP.md              # 84 个知识点 + 主线项目 + 生产就绪检查清单
├── notes/                  # 课件，按模块分目录
│   └── 00-foundations/
│       ├── 01-go.md
│       ├── 02-typescript.md
│       ├── 03-python.md
│       ├── 04-streaming.md
│       ├── 05-engineering.md
│       └── 06-database-cache.md
├── projects/               # 每课一个可运行的练习目录
│   ├── 00-stream-proxy/    # Go：fanIn、并行工具、可取消 SSE
│   ├── 01-ts-agent-core/   # TS：Zod 事件、可取消 sleep、并行工具、SSE
│   ├── 02-py-agent-core/   # Python：Pydantic 事件、TaskGroup 并行工具、SSE
│   ├── 03-streaming/       # TS：SSE 解析器、SSE 服务端、续传与断开即停
│   ├── 04-ship/            # Go：健康检查、优雅退出、多阶段 Dockerfile
│   └── 05-store/           # Go：Postgres 会话/消息/任务队列、迁移、Redis 缓存与限流
├── .github/workflows/ci.yml # 每次 push：Go -race（含 Postgres/Redis 集成测试）、TS、Python、镜像冒烟测试
├── logs/                   # 每日学习日志
└── docs/                   # GitHub Pages 主页
```

## 每一课的结构

```
为什么学这个  →  核心概念（Go / TS / Python 对照）  →  逐行讲解的代码
      →  常见坑  →  练习  →  自测题  →  参考答案与详解
```

## 一起学

- 觉得有用，点个 **Star** 方便追更，每天都会有新内容。
- 发现错误或有更好的写法，欢迎提 [Issue](https://github.com/Duang777/ai-agent-fullstack-roadmap/issues) 或 PR。
- 想一起打卡：Fork 这个仓库，用 `logs/TEMPLATE.md` 写你自己的日志。

## 许可证

- 代码（`projects/` 及其他源码）：[MIT](LICENSE)
- 课件与文档（`notes/`、`logs/`、`ROADMAP.md`）：[CC BY-NC-SA 4.0](notes/LICENSE)，转载请注明出处，禁止商用，改编需以相同协议共享

## Star History

<a href="https://star-history.com/#Duang777/ai-agent-fullstack-roadmap&Date">
  <img src="https://api.star-history.com/svg?repos=Duang777/ai-agent-fullstack-roadmap&type=Date" alt="Star History Chart" width="100%" />
</a>

---

<div align="center">

由 [@duang777](https://github.com/Duang777) 持续更新

</div>
