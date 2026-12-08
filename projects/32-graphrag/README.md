# 32-graphrag · 5.3 GraphRAG 与 Agentic RAG

对应课件：[`notes/05-memory/03-graphrag-agentic-rag.md`](../../notes/05-memory/03-graphrag-agentic-rag.md)

一个虚构公司的 Agent 平台知识库（26 篇短文档），7 道需要串起两三篇文档的多跳问题，一道“有哪些团队”的全局问题。比较一次检索、图检索（Global / Local）和多轮检索 Agent。纯 Go 标准库，不需要数据库和 API key。

| 文件 | 内容 |
|---|---|
| `corpus.go` | 语料、实体表、多跳问题、全局问题的标准答案 |
| `text.go`、`bm25.go` | 分词与 BM25（来自 5.2） |
| `graph.go` | 实体抽取、共现建图、边的出处 |
| `community.go` | Louvain 层次社区发现、模块度 |
| `search.go` | 社区报告、Global search（map-reduce）、Local search、评测 |
| `agent.go` | 多轮检索 Agent、判断器、查询改写 |
| `core_test.go` | 11 个测试 |

```
make test
```

练习 2（并行追查多条链）和练习 3（问题路由）的参考答案在课件末尾。
