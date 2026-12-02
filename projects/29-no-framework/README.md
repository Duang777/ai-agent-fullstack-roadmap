# 29-no-framework · 4.6 框架取舍：不用框架手写工具循环

对应课件：[`notes/04-frameworks/06-no-framework.md`](../../notes/04-frameworks/06-no-framework.md)

纯 Go 标准库，没有第三方依赖。测试用按脚本回复的假模型，不需要 API key。

| 文件 | 内容 |
|---|---|
| `types.go` | 消息、工具调用与结果、`Model` 接口、`Tool`、`Decode[T]`（严格解码） |
| `loop.go` | `Agent.Run`：步数与 token 上限（返回错误）、只重试可重试错误、未知工具、审批、`Done`、并发上限、超时与 panic |
| `state.go` | 可 JSON 序列化的 `State`、`Decide`（参数指纹校验）、`Undecided` |
| `provider.go` | 同一份对话编码成 Anthropic Messages 和 OpenAI Responses 的请求体 |
| `agent_test.go` | 15 个测试 |

```
make test
```

练习 2（不用 SDK 直接调 Responses API）和练习 3（checkpoint 与幂等键）需要你自己写，参考答案在课件末尾。
