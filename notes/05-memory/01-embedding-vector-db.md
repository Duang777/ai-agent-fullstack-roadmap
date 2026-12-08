# 5.1 Embedding 与向量库：pgvector、Qdrant、Milvus

> 第 5 部分 · 第 1 课 ｜ 预计 4–5 小时 ｜ 前置：0.6 数据库与缓存、1.1 Transformer 与 Tokenizer、4.6 框架取舍
>
> 配套练习：`projects/30-embedding/`（16 个测试，其中 6 个需要装了 pgvector 的 Postgres）。前半部分是纯 Go：三种距离和它们什么时候排序一致、Matryoshka 截断后为什么要重新归一化、精确 top-k、一个按论文写的 HNSW（多层图、`M`、`ef_construction`、`ef_search`）、过滤条件让近似检索“少返回结果”的问题和 iterative scan、int8 与二值量化加精排。后半部分在真实的 Postgres 17 + pgvector 里重复同样的现象：三个距离运算符、`vector` 和 `halfvec` 的存储大小、什么写法用不上索引、`hnsw.ef_search` 与召回率、过滤查询只返回 4 条、`binary_quantize` 表达式索引加精排、零向量不进余弦索引。

## 读前说明

模块 05 讲 Agent 的记忆与检索。这一课是地基：文本怎么变成向量，向量怎么存、怎么找最近的几个，以及“找得快”要付出什么代价。

这一课的依据（2026-12-04 查阅）：

- OpenAI embeddings 指南：`text-embedding-3-small` 默认 1536 维，`text-embedding-3-large` 默认 3072 维，可以用 `dimensions` 参数缩短；最大输入 8192 token；向量已归一化为长度 1，因此余弦相似度可以只算点积，余弦和欧氏距离的排序完全相同；推荐用余弦相似度。
- Gemini API embeddings 文档：最新模型 `gemini-embedding-2`（2026 年 4 月更新），文本、图片、视频、音频、PDF 映射到同一个空间；默认 3072 维，支持 128–3072，推荐 768、1536、3072；Matryoshka（MRL）训练；`gemini-embedding-2` 对截短后的向量自动重新归一化，`gemini-embedding-001` 需要手动归一化；`gemini-embedding-2` 不支持 `task_type` 参数，要把任务写进文本前缀（如 `task: search result | query: ...`）；两个模型的向量空间不兼容，升级必须重新生成全部向量。
- pgvector README（最新版 0.8.7）。练习在沙箱里用的是 Debian 13 的 `postgresql-17-pgvector` 包，版本 0.8.0；CI 用 `pgvector/pgvector:pg17` 镜像。下面写到的 pgvector 实测数字都来自 0.8.0。
- Qdrant 文档（Indexing 页，GitHub 最新发布 v1.20.3，2026-12-01）。
- Milvus 文档（v3.0.x，GitHub 最新发布 v3.0.7，2026-11-30）。
- HNSW 论文：Malkov & Yashunin, arXiv:1603.09320。

先想几个问题：

- 两个向量的“距离”有三种常用算法，什么时候它们给出完全一样的排序？
- 把 3072 维的向量截成 768 维，还能直接拿来算点积吗？
- HNSW 为什么快？它的“快”是拿什么换的？
- `WHERE category = 3 ORDER BY embedding <=> q LIMIT 10`，为什么可能只返回 4 条？

## 1. Embedding 是什么

Embedding 模型把一段输入（文本、图片……）映射成一个固定长度的浮点数组。训练目标让“意思相近”的输入落在空间里相近的位置。之后所有检索都只在这些数组上做：给一个查询向量，找离它最近的 k 个。

使用上有几条硬规则：

- **查询和文档必须用同一个模型、同一个维数生成。** 不同模型的空间不兼容，Gemini 文档对 `gemini-embedding-001` 和 `gemini-embedding-2` 明确这么说。换模型就要重新生成全部向量（练习 3）。
- **非对称检索要区分查询和文档。** `gemini-embedding-001` 用 `task_type`（`RETRIEVAL_QUERY` / `RETRIEVAL_DOCUMENT`），`gemini-embedding-2` 用文本前缀（查询 `task: search result | query: {content}`，文档 `title: {title} | text: {content}`）。两边格式不一致，效果会变差。
- **有输入长度上限。** OpenAI 两个模型和 `gemini-embedding-2` 都是 8192 token。Gemini 文档说超出的部分会被静默截断。长文档要先分块（5.2 课）。

| | OpenAI `text-embedding-3-small` | OpenAI `text-embedding-3-large` | Gemini `gemini-embedding-2` |
|---|---|---|---|
| 默认维数 | 1536 | 3072 | 3072 |
| 可缩短 | `dimensions` 参数 | `dimensions` 参数 | `output_dimensionality`，128–3072 |
| 已归一化 | 是 | 是 | 默认维数是；截短后也会自动重新归一化 |
| 最大输入 | 8192 token | 8192 token | 8192 token（所有模态合计） |
| 模态 | 文本 | 文本 | 文本、图片、视频、音频、PDF |

## 2. 三种距离

pgvector 的运算符和练习里的函数一一对应（`TestDistanceValuesMatchPgvectorDocs`、`TestPGOperatorsAndStorage` 用同一组数据对照）：

| 运算符 | 含义 | `[1,2,3]` 和 `[3,1,2]` |
|---|---|---|
| `<->` | 欧氏距离 L2 | √6 ≈ 2.449 |
| `<#>` | **负**内积 | -11 |
| `<=>` | 余弦距离 = 1 − 余弦相似度 | 3/14 ≈ 0.214 |

`<#>` 返回负值，是因为 Postgres 的索引扫描只支持升序，三种距离统一成“越小越相似”。要拿到内积本身得乘以 -1；要拿余弦相似度用 `1 - (a <=> b)`。

**什么时候三种距离排序一致？** 向量都归一化到长度 1 时。这时 ‖a−b‖² = 2 − 2·cos(a,b)，点积就等于余弦相似度，三者是单调关系（`TestNormalizedVectorsRankTheSameUnderAllThreeMetrics`）。OpenAI 指南说的“余弦和欧氏距离排序相同”就是这个原因；pgvector README 也建议：向量已归一化时用内积，最快。

**没有归一化时内积会偏向长向量。** `TestUnnormalizedInnerProductFavoursLongVectors`：查询 `[1,0]`，候选 `[0.9,0.1]` 方向几乎一样，`[3,3]` 方向差 45° 但更长。余弦选前者，内积选后者。

### 2.1 Matryoshka 截断要重新归一化

OpenAI 的 v3 模型和 Gemini 的两个模型都用 Matryoshka 表示学习（MRL）训练：向量的前若干维本身就是一个可用的低维表示。所以可以只存前 768 维，省存储、省计算。

坑在于：**截断后长度不再是 1。** `TestTruncationBreaksUnitLengthUntilRenormalized`：64 维单位向量截到 16 维，长度明显小于 1；不重新归一化就用内积排序，50 个查询的前 10 名和余弦排序全部不一样（这是练习的合成数据，真实数据差多少要自己测）。

- 调 API 时传 `dimensions` / `output_dimensionality`：OpenAI 指南给的手动截断示例里自己做了归一化；Gemini 文档说 `gemini-embedding-2` 会自动重新归一化，`gemini-embedding-001` 要手动做。
- 自己截断已存的向量：一定要重新归一化，或者改用余弦距离（余弦本身会除以长度）。

## 3. 精确检索

最简单的做法：和每个向量算一次距离，用大小为 k 的堆留下最近的 k 个（`ExactTopK`）。复杂度 O(N·d)，召回率永远是 1。

pgvector 不建索引时就是这么做的，README 原话：默认执行精确最近邻检索，召回率完美。几万条以内、或者加了过滤条件只剩很少行时，精确检索往往够用，也是对照“近似检索丢了多少”的标准答案。练习里 Go 的暴力扫描和 pgvector 关掉索引扫描（`SET LOCAL enable_indexscan = off`）的结果完全一致（`TestPGRecallVsEfSearch` 最后一段）。

**召回率 Recall@k** = 近似结果的前 k 个里，有多少个也在精确结果的前 k 个里。pgvector README 建议的监控方法就是：定期拿近似检索和精确检索的结果比一比。

## 4. HNSW

近似最近邻（ANN）索引用一点召回率换速度。pgvector 支持 HNSW 和 IVFFlat，Qdrant 的稠密向量只用 HNSW，Milvus 有 FLAT、IVF_FLAT、IVF_SQ8、IVF_PQ、HNSW、DISKANN 和 GPU 版本等多种。HNSW 是最常用的一个。

### 4.1 结构

HNSW（分层可导航小世界图）是一个多层图：

- 每个点插入时随机抽一个层号，抽中第 l 层的概率随 l 指数下降（练习里 `level = floor(-ln(U) / ln(M))`）。第 0 层有全部点，越往上点越少。`TestHNSWLayersShrinkGeometrically`：5000 个点，M=16，第 1 层 284 个，第 2 层 16 个，大约每层是下一层的 1/16。
- 每层里每个点连着若干个邻居，上限是 `M`（第 0 层是 2M）。
- 搜索从最高层的入口点开始，在每层贪心地走向离查询更近的邻居，走不动了就下一层；到第 0 层，做一次宽度为 `ef` 的最佳优先搜索，返回最近的 k 个。

上层稀疏，一步能跨很远；下层稠密，负责精确定位。这和跳表的思路一样。

### 4.2 三个参数

| 参数 | 作用 | pgvector 默认 | Qdrant 默认 |
|---|---|---|---|
| `m` | 每层每个点最多连几个邻居 | 16 | 16 |
| `ef_construction` / `ef_construct` | 建索引时的候选列表宽度 | 64 | 100 |
| `ef_search` / `ef` | 查询时的候选列表宽度 | 40（`hnsw.ef_search`） | 等于 `ef_construct` |

`m` 和 `ef_construction` 越大，图质量越好、召回越高，但建索引更慢、更占内存；pgvector README 建议没看到召回率问题就用默认值。`ef_search` 是查询时唯一能调的旋钮。

### 4.3 实测：ef_search 换召回率

同一份数据（5000 个 64 维、50 个簇的单位向量，100 个查询，k=10）：

| | ef_search=10 | 40 | 100 |
|---|---|---|---|
| 练习的 Go HNSW 召回率 | 0.860 | 0.968 | 1.000 |
| 平均算距离次数（暴力扫描 5000 次） | 156 | 210 | 398 |
| pgvector 0.8.0 召回率 | 0.988 | 0.999 | 1.000 |

两件事：

- ef 越大召回越高，代价是算更多次距离。ef=100 时召回已经是 1，只算了暴力扫描 8% 的距离。
- 同样的 m 和 ef，pgvector 在 ef=10 时的召回率明显更高。区别在“选哪些邻居”：练习只留最近的 M 个，pgvector 的 `SelectNeighbors`（源码 `src/hnswutils.c`，注释写着 Algorithm 4 from paper）用的是论文里的启发式选择，让邻居分散在不同方向。练习 2 让你实现它。

这些数字只对这份合成数据成立。真实 embedding 的维数更高、分布不同，召回率和成本要在自己的数据上测。

### 4.4 HNSW 的代价

pgvector README 列了几条：

- 建索引比 IVFFlat 慢、更占内存；图放进 `maintenance_work_mem` 时建得快得多，放不下会打印 NOTICE。
- 先导入数据再建索引更快；生产环境用 `CREATE INDEX CONCURRENTLY` 避免阻塞写入。
- **加了近似索引之后，同一个查询的结果可能和以前不一样。** 这是 ANN 的本质，不是 bug。
- `NULL` 向量不进索引；用余弦距离时，零向量也不进索引（`TestPGZeroVectorIsNotInCosineIndex`：同一个查询，走索引查不到零向量那一行，关掉索引扫描就能查到）。零向量没有方向，余弦距离没有定义。

IVFFlat 是另一个选择：先用 k-means 把向量分成 `lists` 个桶，查询时只搜最近的 `probes` 个桶。建得快、内存小，但速度和召回的平衡不如 HNSW，而且必须在有数据之后建（README 建议 `lists` 起步取 行数/1000，百万行以上取 √行数；`probes` 起步取 √lists，默认是 1）。

## 5. 过滤：近似检索最常见的坑

Agent 的检索几乎都带条件：只查这个用户的、这个知识库的、这段时间的。

```sql
SELECT id FROM items WHERE category = 3 ORDER BY embedding <=> $1 LIMIT 10;
```

pgvector README 原文：用近似索引时，过滤是在**扫描索引之后**才做的。条件命中 10% 的行、`hnsw.ef_search` 是默认的 40 时，平均只有 4 行能通过。

实测（`TestPGFilteredSearchAndIterativeScan`，`category = 3` 正好是 10% 的行）：100 个查询**全部**不足 10 条，平均 4.26 条。查询计划是 `Index Scan using items_hnsw` 加 `Filter: (category = 3)`，看上去完全正常。练习的 Go 版 `SearchPostFilter` 得到 4.33 条，是同一个现象。

这比召回率低更危险：调用方拿到 4 条结果，不会知道本来该有 10 条。

> **2026-12-09 更新**：pgvector 1.0（2026-12-08 发布）起，HNSW 默认开启 iterative scan，上面这个“默认只返回 4 条”的现象在 1.0 上不会再出现。上面的数字来自 0.8.0 的默认设置（`hnsw.iterative_scan = off`）；练习测试现在显式设置 `off` 来复现它，两个版本上结果一致。升级到 1.0 要注意 README 的升级说明：带距离过滤条件的查询（如 `WHERE embedding <-> q < 5 ORDER BY ... LIMIT 5`）在默认开启 iterative scan 后可能变慢，建议改写成 `MATERIALIZED` CTE、把距离过滤放到外面，或者 `ALTER DATABASE ... SET hnsw.iterative_scan = off` 恢复旧行为。

解决办法（都来自 pgvector README）：

| 办法 | 适用 |
|---|---|
| **iterative scan**（0.8.0 起）：`SET hnsw.iterative_scan = strict_order` 或 `relaxed_order`，结果不够时自动继续扫索引，直到够了或到 `hnsw.max_scan_tuples`（默认 20,000） | 通用。实测开了之后每个查询都返回 10 条，召回率 0.961 |
| 给过滤列建普通索引（B-tree），让规划器先过滤再精确排序 | 条件很严格、命中行很少时 |
| 部分索引：`CREATE INDEX ... USING hnsw (...) WHERE (category_id = 123)` | 过滤值只有几个时 |
| 按过滤列分区：`PARTITION BY LIST(category_id)` | 过滤值很多时，也用于多租户隔离 |

`strict_order` 保证结果严格按距离排序；`relaxed_order` 允许略微乱序，召回率更好，需要严格顺序时外面再套一层物化 CTE 排一次序。练习的 `SearchIterative` 用“结果不够就把 ef 加倍”模拟这个过程，召回率 0.929，也每次都返回 10 条（`TestPostFilteringLosesResultsIterativeScanFixesIt`）。

**多租户**：pgvector README 指出，多个租户共用一个近似索引时，一个租户的向量会影响另一个租户的召回率和速度；要隔离就用列表分区或分表。Qdrant 有专门的租户索引（`is_tenant`）；它的文档还说，过滤用的 payload 索引要在**导入数据之前**建好，因为它的“可过滤 HNSW”会根据 payload 索引在图里加额外的边，之后再建就要重建 HNSW。几个严格条件组合起来时，Qdrant 还提供 ACORN 搜索算法（搜索时也看邻居的邻居）。

## 6. 什么写法用不上索引

`TestPGIndexOnlyForBareDistanceOperator`：

```sql
-- 走索引：Index Scan using items_hnsw
ORDER BY embedding <=> $1 LIMIT 10;

-- 不走索引：Seq Scan + Sort
ORDER BY 1 - (embedding <=> $1) DESC LIMIT 10;
```

pgvector README 的说法：查询要有 `ORDER BY` 和 `LIMIT`，而且 `ORDER BY` 必须直接是距离运算符的结果（不能是表达式），升序。想要相似度分数，放在 `SELECT` 列表里算，别放在 `ORDER BY` 里。

另外两条：索引的运算符类要和查询的运算符一致（`vector_cosine_ops` 配 `<=>`，`vector_l2_ops` 配 `<->`，`vector_ip_ops` 配 `<#>`），每种距离各建一个索引；表很小时规划器可能认为全表扫描更快。

## 7. 存储与量化

pgvector 的存储大小（`TestPGOperatorsAndStorage` 用 `pg_column_size` 验证了 64 维的情况）：

| 类型 | 每个向量 | 64 维 | 索引维数上限 |
|---|---|---|---|
| `vector` | 4 × 维数 + 8 字节 | 264 | 2,000 |
| `halfvec` | 2 × 维数 + 8 字节 | 136 | 4,000 |
| `bit` | 维数 / 8 + 8 字节 | | 64,000 |
| `sparsevec` | 8 × 非零元素 + 16 字节 | | 1,000 个非零元素 |

注意 `vector` 索引最多 2,000 维。`text-embedding-3-large` 和 `gemini-embedding-2` 默认都是 3072 维，直接建 HNSW 会失败。办法：用 `dimensions` 缩到 2,000 以内；或者用 `halfvec` 表达式索引（4,000 维以内）；或者二值量化。

**int8 量化**：每个分量缩放成一个字节，存储是 float32 的 1/4。练习里召回率 0.985（`TestInt8KeepsRecallAtQuarterTheMemory`）。

**二值量化**：每个分量只留符号位，存储是 float32 的 1/32，用汉明距离比较。损失很大，所以标准做法是“粗排多取，再用原向量精排”。实测（`TestBinaryQuantizationNeedsRerank`、`TestPGBinaryQuantizationWithRerank`）：

| | 只用汉明距离 | 取 40 个再精排 | 取 200 个再精排 |
|---|---|---|---|
| Go | 0.273 | 0.605 | 0.911 |
| pgvector（表达式索引 + 子查询精排） | 0.273 | | 0.920 |

pgvector 的写法：

```sql
CREATE INDEX ON items USING hnsw ((binary_quantize(embedding)::bit(64)) bit_hamming_ops);

SELECT id FROM (
  SELECT id, embedding FROM items
  ORDER BY binary_quantize(embedding)::bit(64) <~> binary_quantize($1) LIMIT 200
) c ORDER BY embedding <=> $1 LIMIT 10;
```

这份合成数据维数低、簇内只靠噪声区分，二值量化表现不好，需要取很多候选。真实的高维 embedding 结果会不同，量化前一定要在自己的数据上测召回率。

## 8. 选哪个

| | pgvector | Qdrant | Milvus |
|---|---|---|---|
| 形态 | Postgres 扩展 | 独立的向量数据库 | 独立的分布式向量数据库 |
| 稠密索引 | HNSW、IVFFlat | HNSW | FLAT、IVF 系列、HNSW、DISKANN、GPU 索引等 |
| 过滤 | SQL `WHERE`；0.8.0 起 iterative scan；部分索引、分区 | payload 索引 + 可过滤 HNSW；ACORN；strict mode 可拒绝未建索引字段上的过滤 | 标量字段索引 |
| 事务、JOIN | 有（就是 Postgres） | 无 | 无 |
| 混合检索 | 配合 Postgres 全文检索，自己做 RRF | 稀疏向量、BM25 全文索引（v1.20.0 起支持 BM25 打分） | 稀疏向量、BM25 |
| 扩展 | 纵向加机器；只读副本；Citus 等分片 | 分布式集群 | 为大规模分布式设计 |

我的建议：**已经有 Postgres、向量在千万级以内，先用 pgvector。** 向量和业务数据在同一个事务里，删除用户时向量一起删，权限过滤直接 JOIN，备份和复制沿用现有方案（README：pgvector 走 WAL，支持复制和时间点恢复）。等到单机内存放不下索引、或者需要 Qdrant / Milvus 的专门能力（更复杂的过滤图算法、GPU 索引、磁盘索引）时再迁移。迁移成本主要是数据同步和过滤逻辑重写，所以检索层要有一个自己的接口，别让业务代码直接拼 SQL。

## 9. 练习代码导读

`projects/30-embedding/`：

| 文件 | 内容 |
|---|---|
| `vec.go` | 点积、L2、余弦距离、归一化、Matryoshka 截断 |
| `exact.go` | 精确 top-k（堆）、Recall |
| `data.go` | 带簇结构的合成数据，固定种子 |
| `hnsw.go` | HNSW：分层、插入、最佳优先搜索、后过滤、iterative 搜索 |
| `quant.go` | int8 量化、二值量化、汉明距离、精排 |
| `pg.go` | pgvector：建表、批量写入（`text[]` 转 `vector[]`）、`SET LOCAL` 查询、EXPLAIN |
| `core_test.go` | 10 个纯 Go 测试 |
| `pg_test.go` | 6 个 pgvector 测试，没有 `DATABASE_URL` 时跳过 |

```
cd projects/30-embedding
make test                                   # 纯 Go 测试；pgvector 测试会跳过
DATABASE_URL=postgres://... make test       # 连上装了 pgvector 的 Postgres 全部跑
```

本地起一个带 pgvector 的 Postgres：`docker run -d -e POSTGRES_PASSWORD=postgres -p 5432:5432 pgvector/pgvector:pg17`。

## 10. 常见的坑

- **查询和文档用了不同的模型、不同的维数、不同的任务前缀。** 结果不会报错，只是检索质量很差。
- **换了 embedding 模型却没有重新生成旧数据。** 两个空间不兼容，混在一起比较没有意义。
- **自己截断向量后没有重新归一化，又用内积排序。**
- **以为过滤查询一定返回 LIMIT 条。** HNSW 后过滤会少返回，而且不报错。开 iterative scan，或者用部分索引、分区。
- **ORDER BY 里写表达式。** 用不上索引，变成全表扫描。
- **用 `<#>` 却忘了它是负内积。**
- **3072 维直接建 `vector` 的 HNSW。** 上限 2,000 维。
- **多租户共用一个近似索引。** 互相影响召回率和速度。
- **只看延迟，不看召回率。** 定期拿精确检索当基准测召回率。
- **零向量。** 余弦距离没有定义，也不进余弦索引。写入前检查。

## 11. 练习

### 练习 1：读懂并跑通（必做）

- `make test`，纯 Go 的 10 个测试通过。用 Docker 起一个 pgvector，设置 `DATABASE_URL` 再跑，16 个测试全部通过。
- 读 `TestPostFilteringLosesResultsIterativeScanFixesIt`，回答：如果把过滤条件改成命中 1% 的行，默认 `ef_search=40` 时平均会返回几条？先估算，再改代码验证。
- 把 HNSW 的 `M` 从 16 改成 8 和 32，`ef_search` 固定 40，记录召回率和平均算距离次数。
- 在 psql 里对过滤查询分别运行 `EXPLAIN ANALYZE`，比较默认和开了 `hnsw.iterative_scan` 的计划与耗时。

### 练习 2：启发式邻居选择（必做）

论文 Algorithm 4：从近到远看候选，只有当候选离新点比离所有已选邻居都近时才选它，选满 M 个为止；不够 M 个时，用被跳过的候选补齐（论文的 keepPrunedConnections）。直觉是：如果候选离某个已选邻居更近，那个方向已经有人了，不必再连一条边。

- 给 `HNSW` 加 `Heuristic bool`，插入新点选邻居、邻居超出上限时裁剪，都用这个算法。
- 写测试：同一份数据、同样的 M=16、ef_construction=64，比较 `ef_search` 为 10 和 40 时两种选择的召回率和平均算距离次数。
- 召回率提高了，算距离的次数呢？比较时要固定什么才公平？

### 练习 3：换 embedding 模型（选做）

线上已经有 `old-64` 模型生成的向量，要切到 `new-32`。切换期间两套向量都要能查。

- 一张表存所有模型：`(model, item_id)` 主键，`embedding vector`（不写维数），`dims` 列加 `CHECK (vector_dims(embedding) = dims)`。
- 每个模型一个部分表达式索引：`USING hnsw ((embedding::vector(64)) vector_cosine_ops) WHERE model = 'old-64'`。
- 写入时检查维数；查询的写法必须和索引一致（同样的 cast、同样的 `WHERE model = ...`）。
- 测试：两个模型的查询各自用上自己的索引；用 64 维的查询去查 `new-32`，数据库直接报错。

## 12. 自测题

1. 三种距离在什么条件下排序完全一致？为什么？
2. pgvector 的 `<#>` 为什么返回负内积？
3. 把 3072 维的 Matryoshka 向量截成 768 维后，直接用内积排序会有什么问题？OpenAI 和 Gemini 各自怎么处理？
4. 为什么查询和文档必须用同一个模型？`gemini-embedding-2` 的非对称检索怎么区分查询和文档？
5. HNSW 的分层结构起什么作用？层数是怎么决定的？
6. `m`、`ef_construction`、`ef_search` 分别影响什么？哪个能在查询时调？
7. 同样的参数，pgvector 在 ef_search=10 时召回率比练习的实现高，主要原因是什么？
8. 过滤条件命中 10% 的行、ef_search=40，为什么平均只返回大约 4 条？有哪些办法？
9. `ORDER BY 1 - (embedding <=> q) DESC` 为什么用不上索引？
10. 为什么零向量不进余弦索引？
11. `text-embedding-3-large` 的 3072 维向量在 pgvector 里怎么建索引？
12. 二值量化为什么要“多取再精排”？取多少个怎么定？
13. 什么情况下先用 pgvector，什么情况下考虑 Qdrant 或 Milvus？

## 13. 自测题答案

1. 所有向量都归一化到长度 1 时。此时点积等于余弦相似度，且 ‖a−b‖² = 2 − 2·cos(a,b)，三者是单调关系，所以排序相同。
2. Postgres 的索引扫描只支持升序。返回负内积，三种距离就统一成“越小越相似”，都能用 `ORDER BY ... ASC LIMIT` 走索引。
3. 截断后长度小于 1，而且每个向量缩短的比例不同，内积会受长度影响，排序和余弦不一致。OpenAI 指南的手动截断示例在截断后自己做归一化（用 `dimensions` 参数由 API 返回短向量）；Gemini 文档说 `gemini-embedding-2` 对截短的维数自动重新归一化，`gemini-embedding-001` 要手动归一化。
4. 不同模型的向量空间不兼容，坐标没有可比性。`gemini-embedding-2` 不支持 `task_type`，要把任务写进文本：查询用 `task: search result | query: {content}`，文档用 `title: {title} | text: {content}`（没有标题写 `title: none`）。
5. 上层点少、边跨度大，用来快速接近目标区域；下层点多，用来精确定位。层号在插入时随机抽取，抽中更高层的概率指数下降，所以每升一层点数约为下一层的 1/M。
6. `m` 是每层每个点最多的邻居数，影响图质量、内存和建索引时间；`ef_construction` 是建索引时的候选宽度，越大图质量越好、建得越慢；`ef_search` 是查询时的候选宽度，越大召回越高、查询越慢。只有 `ef_search` 能在查询时调（pgvector 用 `SET hnsw.ef_search` 或 `SET LOCAL`）。
7. 邻居选择方式不同。练习只留最近的 M 个，邻居可能都挤在同一个方向；pgvector 的 `SelectNeighbors` 实现了论文的启发式选择（Algorithm 4），邻居分布在不同方向，图的导航性更好。
8. 近似索引先按距离取出大约 ef_search 个候选，再在这些候选上过滤。40 个候选里 10% 能通过，就是 4 个。办法：开 `hnsw.iterative_scan`（结果不够时继续扫索引）；给过滤列建 B-tree 索引让规划器先过滤再精确排序；过滤值少时建部分索引；过滤值多时按该列分区。
9. pgvector 的索引只能服务 `ORDER BY 距离运算符 ASC LIMIT n` 这种形式。写成表达式后规划器无法把排序交给索引，只能全表扫描再排序。
10. 零向量没有方向，余弦距离没有定义（除以零）。pgvector README 明确说余弦距离的索引不收零向量；NULL 向量也不进任何索引。
11. `vector` 类型的索引最多 2,000 维。可以：调 API 时用 `dimensions` 缩到 2,000 以内（MRL 训练的模型损失较小）；用 `halfvec` 表达式索引（最多 4,000 维），如 `USING hnsw ((embedding::halfvec(3072)) halfvec_cosine_ops)`；或用 `binary_quantize` 表达式索引再精排。
12. 二值量化每维只留 1 bit，距离非常粗，前 k 个里错的很多。多取一些候选，再用原向量算精确距离重排，就能把真正的近邻找回来。取多少要在自己的数据上测：画出“候选数 → 召回率”的曲线，找到够用的点。练习的数据里取 40 个只有 0.605，取 200 个到 0.911。
13. 已经有 Postgres、向量在单机能放下的规模、需要和业务数据一起做事务和权限过滤时，先用 pgvector。需要专门的过滤图算法、大规模分布式、GPU 或磁盘索引，或者向量规模超出单机时，考虑 Qdrant 或 Milvus。无论选哪个，检索层都要有自己的接口，方便以后迁移。

## 14. 参考答案

### 练习 1

- 命中 1% 的行：40 个候选里平均只有 0.4 个能通过。练习的数据上实测平均 0.47 条，大部分查询一条都拿不到。
- 写课时实测（`ef_search=40`）：M=8 召回率 0.795、平均算 186 次距离；M=16 是 0.968、210 次；M=32 是 0.999、298 次。M 越大，图的连通性越好，召回越高，每一步要看的邻居也越多。数据和种子是固定的，你跑出来应该是同样的数字。
- `EXPLAIN ANALYZE` 里，开了 iterative scan 的查询仍然是 `Index Scan`，但实际扫描的元组更多，耗时更长，返回的行数够了。

### 练习 2

`hnsw.go` 的改动（`diff` 输出，`>` 开头的是新增行，`<` 开头的是删掉的行）：

```
14a15,16
> 	// Heuristic 为 true 时用论文 Algorithm 4 选邻居：只留下“离新点比离已选邻居都近”的候选，让邻居分布在不同方向。
> 	Heuristic bool
56c58
< 		neigh := firstN(cands, h.M)
---
> 		neigh := h.selectNeighbors(cands, h.M)
78c80,113
< 	return IDs(hs[:keep])
---
> 	return IDs(h.selectNeighbors(hs, keep))
> }
> 
> // selectNeighbors 的输入按到目标点的距离从近到远排好。
> func (h *HNSW) selectNeighbors(cands []Hit, m int) []Hit {
> 	if !h.Heuristic {
> 		return firstN(cands, m)
> 	}
> 	var out, skipped []Hit
> 	for _, c := range cands {
> 		if len(out) >= m {
> 			break
> 		}
> 		good := true
> 		for _, r := range out {
> 			if h.Metric(h.data[c.ID], h.data[r.ID]) < c.Dist { // 离某个已选邻居更近：那个方向已经有人了
> 				good = false
> 				break
> 			}
> 		}
> 		if good {
> 			out = append(out, c)
> 		} else {
> 			skipped = append(skipped, c)
> 		}
> 	}
> 	// 论文的 keepPrunedConnections：不够 m 个时用被跳过的补齐
> 	for _, c := range skipped {
> 		if len(out) >= m {
> 			break
> 		}
> 		out = append(out, c)
> 	}
> 	return out
```

测试：

```go
package embedding

import "testing"

func TestHeuristicNeighborSelection(t *testing.T) {
	data, qs := fixture()
	truth := func(q Vec) []Hit { return ExactTopK(data, q, 10, MetricCosine, nil) }
	recall := func(heuristic bool, ef int) (float64, int) {
		h := NewHNSW(16, 64, MetricCosine, 7)
		h.Heuristic = heuristic
		for _, v := range data {
			h.Add(v)
		}
		h.EfSearch = ef
		visits := 0
		r := meanRecall(qs, func(q Vec) []Hit { hs, v := h.Search(q, 10); visits += v; return hs }, truth)
		return r, visits / len(qs)
	}
	for _, ef := range []int{10, 40} {
		rs, vs := recall(false, ef)
		rh, vh := recall(true, ef)
		t.Logf("ef=%d 简单选择 %.3f（%d 次距离）；启发式 %.3f（%d 次距离）", ef, rs, vs, rh, vh)
		if rh < rs {
			t.Fatalf("heuristic worse at ef=%d: %.3f < %.3f", ef, rh, rs)
		}
	}
}
```

写课时的沙箱结果：

| | ef_search=10 | ef_search=40 |
|---|---|---|
| 简单选择 | 0.860（平均 156 次距离） | 0.968（210 次） |
| 启发式 | 0.978（211 次） | 1.000（393 次） |

召回率提高了，但算距离的次数也增加了。所以“启发式在同样的 ef 下召回更高”还不能直接说明它更好，公平的比较是**固定召回率看成本**，或者固定成本看召回率：比如简单选择要把 ef 调到多少才能到 0.978，那时算了多少次距离。这和第 4.3 节表格一样，要画“距离次数 → 召回率”的曲线，而不是只比同一个 ef。

### 练习 3

`migrate.go`：

```go
package embedding

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// 换 embedding 模型时，新旧向量不在同一个空间里，不能混着比。
// 做法：同一张表按 model 存多份向量（维数可以不同），每个模型一个部分索引，查询时必须带上 model。
const MigrationSchema = `
CREATE EXTENSION IF NOT EXISTS vector;
DROP SCHEMA IF EXISTS %[1]s CASCADE;
CREATE SCHEMA %[1]s;
CREATE TABLE %[1]s.embeddings (
  model     text   NOT NULL,
  item_id   int    NOT NULL,
  dims      int    NOT NULL,
  embedding vector NOT NULL,              -- 不写维数，才能放不同维数的向量
  PRIMARY KEY (model, item_id),
  CHECK (vector_dims(embedding) = dims)
);
CREATE INDEX emb_old ON %[1]s.embeddings USING hnsw ((embedding::vector(64)) vector_cosine_ops) WHERE model = 'old-64';
CREATE INDEX emb_new ON %[1]s.embeddings USING hnsw ((embedding::vector(32)) vector_cosine_ops) WHERE model = 'new-32';
`

type ModelSpec struct {
	Name string
	Dims int
}

func SetupMigration(ctx context.Context, pool *pgxpool.Pool, schema string) error {
	_, err := pool.Exec(ctx, fmt.Sprintf(MigrationSchema, schema))
	return err
}

func PutEmbedding(ctx context.Context, pool *pgxpool.Pool, schema string, m ModelSpec, id int, v Vec) error {
	if len(v) != m.Dims {
		return fmt.Errorf("model %s wants %d dims, got %d", m.Name, m.Dims, len(v))
	}
	_, err := pool.Exec(ctx, fmt.Sprintf(`INSERT INTO %s.embeddings VALUES ($1, $2, $3, $4::vector)
	  ON CONFLICT (model, item_id) DO UPDATE SET embedding = EXCLUDED.embedding`, schema),
		m.Name, id, m.Dims, Literal(v))
	return err
}

// SearchModel 的 SQL 必须和部分索引的写法一致（同样的 cast、同样的 WHERE），否则用不上索引。
func SearchModelSQL(schema string, m ModelSpec) string {
	return fmt.Sprintf(`SELECT item_id FROM %s.embeddings WHERE model = '%s'
	  ORDER BY embedding::vector(%d) <=> $1::vector(%d) LIMIT 5`, schema, m.Name, m.Dims, m.Dims)
}
```

`migrate_test.go`：

```go
package embedding

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestModelMigrationKeepsSpacesApart(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const schema = "lesson_5_1_migrate"
	defer pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	if err := SetupMigration(ctx, pool, schema); err != nil {
		t.Fatal(err)
	}
	oldM, newM := ModelSpec{"old-64", 64}, ModelSpec{"new-32", 32}
	data, _ := fixture()
	for id := 0; id < 300; id++ {
		if err := PutEmbedding(ctx, pool, schema, oldM, id, data[id]); err != nil {
			t.Fatal(err)
		}
		// “新模型”：这里用另一份随机数据代替，重点是它和旧向量不在同一个空间
		if err := PutEmbedding(ctx, pool, schema, newM, id, Clustered(1, 32, 1, 0.1, int64(id))[0]); err != nil {
			t.Fatal(err)
		}
	}
	if err := PutEmbedding(ctx, pool, schema, newM, 1, data[1]); err == nil {
		t.Fatal("64-dim vector accepted for 32-dim model")
	}
	if _, err := pool.Exec(ctx, "ANALYZE "+schema+".embeddings"); err != nil {
		t.Fatal(err)
	}

	for _, m := range []ModelSpec{oldM, newM} {
		q := Literal(data[0][:m.Dims])
		var plan []string
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off; SET LOCAL enable_bitmapscan = off"); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, "EXPLAIN "+SearchModelSQL(schema, m), q)
			if err != nil {
				return err
			}
			plan, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"old-64": "emb_old", "new-32": "emb_new"}[m.Name]
		if !strings.Contains(strings.Join(plan, "\n"), want) {
			t.Fatalf("%s did not use %s:\n%s", m.Name, want, strings.Join(plan, "\n"))
		}
	}
	// 用旧模型的 64 维查询去查新模型的列：维数对不上，数据库直接报错，而不是返回一堆没意义的结果
	if _, err := pool.Exec(ctx, SearchModelSQL(schema, newM), Literal(data[0])); err == nil {
		t.Fatal("cross-model query should fail on dimension mismatch")
	}
}
```

要点：

- `embedding vector` 不写维数，同一列才能放不同维数的向量；pgvector README 的 FAQ 给的就是这个做法，索引只能建在同一维数的行上，所以用“表达式 cast + 部分索引”。
- 查询要和索引写得一模一样：`embedding::vector(64)` 和 `WHERE model = 'old-64'`，否则规划器认不出来。
- 表只有 300 行时，规划器更愿意用主键索引过滤后排序，所以测试里关掉了顺序扫描和位图扫描，只为确认“能用上”向量索引。数据量大时它会自己选。
- 维数不对时数据库直接报错，比静默返回无意义的结果好。切换完成、确认新模型效果后，删掉旧模型的行和索引。

练习 2 和练习 3 的代码在写课时的沙箱里跑通了（连同原有测试共 18 个，`-race` 通过）。

## 完成标准

- `make test` 通过；连上 pgvector 后 16 个测试全部通过。
- 能说清楚三种距离什么时候排序一致，`<#>` 为什么是负的。
- 能解释 Matryoshka 截断后为什么要重新归一化，以及 OpenAI、Gemini 各自怎么处理。
- 能画出 HNSW 的分层结构，说出 `m`、`ef_construction`、`ef_search` 各影响什么。
- 能解释过滤查询为什么少返回结果，并说出至少三种解决办法。
- 能用召回率而不是“感觉”评估一个近似索引或量化方案。
- 能根据项目情况在 pgvector、Qdrant、Milvus 之间做选择并给出理由。
