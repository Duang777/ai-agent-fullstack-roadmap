# 33-memory · 5.4 Agent 记忆

对应课件：[`notes/05-memory/04-agent-memory.md`](../../notes/05-memory/04-agent-memory.md)

一段两周的模拟对话（用户搬家、截止日期推迟、换了常用语言）和助手的 10 条经历，用来比较几种记忆写法和取法。纯 Go 标准库。

| 文件 | 内容 |
|---|---|
| `memtool.go` | Anthropic memory 工具（memory_20250818）的处理器：六个命令、路径校验、脱敏、大小上限 |
| `semantic.go` | 事实抽取、只追加的笔记、按键更新并保留历史的事实表 |
| `episodic.go` | 情景记忆：新近度 / 重要性 / 相关性检索、遗忘 |
| `queue.go` | MemGPT 式上下文队列：内存压力提醒、驱逐、递归摘要、回忆存储 |
| `script.go` | 模拟对话与检查题 |
| `core_test.go` | 11 个测试 |

```
make test
```

练习 2（后台写入）和练习 3（反思）的参考答案在课件末尾。
