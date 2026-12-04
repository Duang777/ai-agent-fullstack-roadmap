# 30-embedding · 5.1 Embedding 与向量库

对应课件：[`notes/05-memory/01-embedding-vector-db.md`](../../notes/05-memory/01-embedding-vector-db.md)

前半部分纯 Go（距离、精确 top-k、HNSW、量化），后半部分连真实的 Postgres + pgvector 重复同样的现象。合成数据用固定种子，不需要任何 API key。

| 文件 | 内容 |
|---|---|
| `vec.go` | 点积、L2、余弦距离、归一化、Matryoshka 截断 |
| `exact.go` | 精确 top-k、Recall@k |
| `data.go` | 带簇结构的合成单位向量 |
| `hnsw.go` | HNSW：分层图、`M` / `EfConstruction` / `EfSearch`、后过滤、iterative 搜索 |
| `quant.go` | int8 量化、二值量化、汉明距离、精排 |
| `pg.go` | pgvector 建表、批量写入、`SET LOCAL` 查询、EXPLAIN |
| `core_test.go` | 10 个纯 Go 测试 |
| `pg_test.go` | 6 个 pgvector 测试（没有 `DATABASE_URL` 时跳过） |

```
docker run -d -e POSTGRES_PASSWORD=postgres -p 5432:5432 pgvector/pgvector:pg17
DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable make test
```

练习 2（启发式邻居选择）和练习 3（换 embedding 模型）需要你自己写，参考答案在课件末尾。
