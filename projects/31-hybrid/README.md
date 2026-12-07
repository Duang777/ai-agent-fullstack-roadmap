# 31-hybrid · 5.2 分块、混合检索与 Rerank

对应课件：[`notes/05-memory/02-chunking-hybrid-rerank.md`](../../notes/05-memory/02-chunking-hybrid-rerank.md)

一份 30 篇的 Agent 平台运维手册（中文夹错误码和配置项）和 24 条带标注的查询，比较 BM25、向量、各种融合和重排的 Recall@5 与 MRR。语义模型是一个同义词表做的玩具模型，不需要任何 API key。

| 文件 | 内容 |
|---|---|
| `text.go` | 分词：编号保持完整、中文 bigram |
| `chunk.go` | 固定长度、递归、按 Markdown 标题分块；拼标题路径 |
| `bm25.go` | BM25 |
| `dense.go` | 玩具语义模型与精确向量检索 |
| `fuse.go` | RRF、原始分数相加、min-max 后相加 |
| `rerank.go` | 重排接口与玩具交叉打分 |
| `eval.go` | Recall@k、MRR |
| `corpus.go` | 语料、同义词表、查询集 |
| `pg.go` | Postgres 全文（bigram 列 + GIN）、pgvector、一条 SQL 的 RRF |
| `core_test.go` | 10 个纯 Go 测试 |
| `pg_test.go` | 5 个 Postgres 测试（没有 `DATABASE_URL` 时跳过） |

```
make test
DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable make test
```

练习 2（分开调和测 RRF 权重）和练习 3（按文档去重、扩展上下文）的参考答案在课件末尾。
