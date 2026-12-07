# 5.2 分块、混合检索（BM25 + 向量）与 Rerank

> 第 5 部分 · 第 2 课 ｜ 预计 4–5 小时 ｜ 前置：5.1 Embedding 与向量库
>
> 配套练习：`projects/31-hybrid/`（15 个测试，其中 5 个需要装了 pgvector 的 Postgres）。纯 Go 部分：中英混排分词（编号保持完整、中文切 bigram）、三种分块（固定长度、递归、按 Markdown 标题）、把标题路径拼到块前面、手写 BM25、玩具语义模型、RRF 与两种线性融合、重排，以及一套 24 条带标注的查询，算 Recall@5 和 MRR。Postgres 部分：`'simple'` 配置不切中文、解析器会拆开带连字符的编号、`ts_rank` 不看词的稀有程度、一条 SQL 写完 RRF、GIN 索引。

## 读前说明

5.1 讲了向量怎么找最近邻。这一课往前一步、往后一步：前面是**文档怎么切成块**，后面是**单靠向量为什么不够，以及怎么把多路结果合并、重新排序**。

这一课的依据（2026-12-08 查阅）：

- Anthropic《Introducing Contextual Retrieval》（2024-09-19）：embedding 会漏掉精确匹配（举的例子是错误码 TS-999），BM25 能补上；embedding 加 BM25 好过只用 embedding；给每块加上下文、再加重排，收益可以叠加；具体数字见第 6 节。
- Qdrant 文档 Hybrid and Multi-Stage Queries：`prefetch` 加 `rrf` / `dbsf` 融合；RRF 公式和默认 k=2；v1.16 起可设 k，v1.17 起支持带权重的 RRF；不归一化就把稠密分数和 BM25 分数按 alpha 相加不可靠。
- PostgreSQL 19 文档 12.3 Controlling Text Search：`ts_rank` 按匹配词的出现频率打分，`ts_rank_cd` 还考虑词之间的距离；两个函数都不用全局信息。
- Cohere Rerank 文档：当前模型 `rerank-v5.0-pro` / `rerank-v5.0-fast`，支持 100 多种语言，结构化数据建议转成 YAML 字符串再送进去。
- Voyage Rerankers 文档：重排模型是交叉编码器，查询和文档一起处理，比分别编码的 embedding 准；当前推荐 `rerank-3` / `rerank-3-lite`，上下文 32,000 token，一次最多 1,000 篇文档。

先想几个问题：

- 用户搜 `E5041`，向量检索为什么可能一条都找不到？
- 用户搜“长连接一会儿没消息就掉线”，文档里写的是“WebSocket 空闲超过 30 秒就断开”，BM25 为什么找不到？
- BM25 分数是 12.7，余弦相似度是 0.83，怎么合并？
- 重排模型更准，为什么不直接拿它检索全部文档？

## 1. 分块

Embedding 模型有输入上限（5.1 课：OpenAI 和 Gemini 都是 8192 token），一篇长文档的向量也会把很多主题平均到一起，检索不准。所以要先切成块，以块为单位建索引、检索。Anthropic 那篇文章的说法是“通常不超过几百个 token”。

### 1.1 三种切法

| 切法 | 做法 | 问题 |
|---|---|---|
| 固定长度 | 每 N 个字符一块，相邻块重叠 M 个 | 会切在句子、表格、代码中间 |
| 递归 | 先按段落切，太长的段落按句子切，再太长按逗号切，最后才按字符硬切；然后把相邻小段合并到不超过 N | 实现稍复杂，最常用 |
| 按结构 | 按 Markdown 标题、HTML 标签、代码的函数分节，每节再递归切 | 依赖文档格式 |

`TestRecursiveChunksStayUnderSizeAndCutAtBoundaries`：同一份运维手册切成不超过 60 个字的块，递归切分的 6 块全部断在分隔符上，固定长度切分有 3 块断在句子中间。练习的 `RecursiveChunks` 用 `strings.SplitAfter` 把分隔符留在前一段末尾，所以所有块拼起来就是原文，每块还记着在原文中的偏移（`Start`/`End`），以后做引用高亮要用。

**重叠**（overlap）让落在边界上的句子在两块里都有，代价是索引变大、同一段话可能出现两次。递归切分本来就尽量在边界断开，重叠可以小一些。

块的大小没有通用答案。Anthropic 那篇文章也只是说块的大小、边界、重叠都会影响检索效果。办法是第 5 节的评测：用你自己的查询集比较几种切法。

### 1.2 块丢了上下文

切出来的块经常离开上下文就看不懂。Anthropic 的例子：一块写着“公司收入比上一季度增长 3%”，单看这块不知道是哪家公司、哪个季度。

练习里的例子（`TestContextualizedChunksAreFindableByHeadingWords`）：

```
# 网关
## WebSocket 保活
空闲超过 30 秒没有任何帧就断开。客户端每 20 秒发一次 ping。
```

这一块正文里既没有“WebSocket”也没有“保活”，搜“WebSocket 保活”时，只索引正文的 BM25 一条都找不到。把标题路径拼到块前面再建索引（`Chunk.Contextualize()`，得到“运维手册 > 网关 > WebSocket 保活”加正文），它就排第一。

这是 **Contextual Retrieval** 最便宜的版本。Anthropic 的做法是：把整篇文档和这一块交给 Claude，让它为这一块写一段 50–100 token 的说明，拼到块前面，embedding 和 BM25 两个索引都用拼接后的文本。文档用 prompt caching 缓存，按他们的估算，一次性生成成本约每百万文档 token 1.02 美元。他们也说试过给每块加整篇文档的通用摘要，收益很小。

## 2. 两种检索各有盲区

### 2.1 BM25

BM25 是 TF-IDF 的改进版，练习的 `BM25` 照公式实现：

```
score(D, Q) = Σ IDF(q) · tf·(k1+1) / (tf + k1·(1 − b + b·|D|/avgdl))
IDF(q)      = ln((N − n + 0.5)/(n + 0.5) + 1)
```

三个要点（`TestBM25RareTermsSaturationAndLength`）：

- **稀有词权重高**：只在 1 篇文档里出现的 `e9999`，IDF 是 21 篇都有的“超时”的 5 倍以上。查“超时 e9999”，含 `e9999` 的文档排第一。
- **词频饱和**：同一个词出现 10 次，分数不到出现 1 次的 2.5 倍（k1 控制，默认 1.2）。
- **长度惩罚**：长文档里词更多，按 `|D|/avgdl` 打折（b 控制，默认 0.75）。

**中文要先切词。** BM25 以词为单位，中文没有空格。练习的 `Tokenize` 把连续汉字切成相邻两字的 bigram（“网关超时”→ 网关、关超、超时），ASCII 的字母数字连同中间的 `_ . -` 保持完整（`E5041`、`proxy.read_timeout`、`ts-999` 都是一个词）。bigram 不需要词典，召回高，但会产生“关超”这种无意义的词。生产中常用词典分词（jieba 等）或者两者都建。

### 2.2 向量

练习没有调用真实的 embedding 模型，而是用一个**玩具语义模型**（`ConceptEmbedder`）：一张同义词表，“太慢”“卡住”“超时”映射到同一维。它刻意模拟真实 embedding 的两个特点：

- 懂近义词：字面不同也能匹配；
- 不认识编号：`E5041`、`x509` 不在词表里，对向量毫无贡献。

真实模型强得多，但第二点在真实模型上同样存在，Anthropic 文章举的就是错误码的例子。

### 2.3 实测

语料是 30 篇 Agent 平台运维手册（中文夹着错误码和配置项），24 条带标注的查询分三类：编号类（`E5041`、`statement_timeout`）、换说法类（“长连接一会儿没消息就掉线”）、两者都有（“E4011 登录过期”）。`TestEachRetrieverHasBlindSpots`：

| | 编号类 Recall@5 | 换说法类 Recall@5 |
|---|---|---|
| BM25 | 1.000 | 0.500 |
| 向量 | 0.625 | 1.000 |

纯错误码 `E5041`，向量检索一个结果都没有；“长连接一会儿没消息就掉线”，BM25 只匹配到“连接”这个 bigram，排在前面的是 Redis 和数据库连接池的文档。

**两者互补**，这就是混合检索的出发点。

## 3. 融合

两路各返回一个排好序的列表，怎么合成一个？

### 3.1 RRF

Reciprocal Rank Fusion（Cormack 等，2009）只看名次：

```
score(d) = Σ  w_r / (k + rank_r(d))      rank 从 1 开始
```

在两路里都排得靠前的文档分数最高。不用原始分数，所以 BM25（没有上界）和余弦相似度（-1 到 1）可以直接合并。`TestRRFMath`：一个文档在两路都排第 2，分数 2/62 ≈ 0.0323；另一个只在一路排第 1，分数 1/61 ≈ 0.0164，前者赢。

k 控制名次之间的差距：k 越大，第 1 名和第 10 名的分数越接近。练习用 60。Qdrant 的公式里 rank 从 0 开始，默认 k=2，v1.16 起可以设置。

**带权重的 RRF**（Qdrant v1.17 起）：给更可靠的那一路更高的权重。Qdrant 文档的建议值得照做：有评测集就把查询分成两半，一半调权重、另一半测；没有评测集就用默认的等权，凭感觉调的权重很难稳定地胜过默认值。练习 2 就做这件事。

### 3.2 线性加权：先归一化

另一种做法是把两路分数加权相加：`α·BM25 + (1−α)·余弦`。直接相加是错的：BM25 分数可以到十几，余弦不超过 1，结果几乎只剩 BM25。Qdrant 文档专门提醒了这一点，而且两种分数的范围还会随查询变化。

修正办法是先把每一路在本次结果里缩放到 [0,1]（min-max），再相加。Qdrant 的 DBSF 用均值 ± 3 倍标准差做端点来归一化，思路一样。

### 3.3 实测

`TestHybridFusionMethods`，全部 24 条查询：

| | Recall@5 | MRR@5 |
|---|---|---|
| BM25 | 0.833 | 0.792 |
| 向量 | 0.875 | 0.806 |
| 原始分数直接相加（α=0.5） | 0.917 | 0.868 |
| min-max 后相加（α=0.5） | 1.000 | 0.938 |
| RRF（k=60） | 1.000 | 0.924 |

- 任何一种融合都比单路好。
- 原始分数直接相加在换说法类查询上只有 0.750 的召回，被 BM25 带偏了。
- 在这份数据上 min-max 加权的 MRR 略高于 RRF。Qdrant 文档的结论也是两者没有谁总是更好，要用评测集选。RRF 的好处是不用调 α、不依赖分数分布，是安全的默认值。

**MRR**（Mean Reciprocal Rank）：每条查询取 1/第一个相关结果的名次，再取平均。第一名就对是 1，第二名才对是 0.5。Recall@5 只管“前 5 个里有没有”，MRR 还管“排第几”。给模型的上下文通常只放前几块，所以排序很重要。

## 4. 重排

### 4.1 为什么要两阶段

Embedding 模型是**双编码器**：查询和文档各自编码成向量，文档的向量可以提前算好、建索引，查询时只算一次查询向量。快，但查询和文档在编码时互相看不见。

重排模型是**交叉编码器**（Voyage 文档的说法）：把查询和一篇文档拼在一起送进模型，模型能看到两者之间的细节，打分更准。代价是每个“查询-文档”对都要跑一次模型，没法提前算，只能用在少量候选上。

所以标准流程是两阶段：先用便宜的检索（BM25 + 向量 + 融合）召回几十到一两百个候选，再用重排模型精排，取前几个给大模型。Anthropic 的实验召回前 150 个，重排后取前 20 个。

### 4.2 实测

练习用 `ToyCrossScorer` 模拟“同时看查询和文档”：查询里的编号是否原样出现、概念重合度、字面覆盖率，三项相加。它不是真的模型，只为让练习能离线跑。`TestRerankFixesTopPositions`：

- RRF 取前 20 个候选，重排后取前 5 个：MRR 从 0.924 升到 0.958，Recall@5 保持 1.000。
- **重排只能在候选里挑。** 只用向量召回候选再重排，编号类查询的召回率仍然上不去：候选里没有的文档，重排找不回来。所以第一阶段的召回率决定了上限，重排决定前几名的顺序。

### 4.3 真实的重排服务

| | Cohere | Voyage |
|---|---|---|
| 当前模型 | `rerank-v5.0-pro`、`rerank-v5.0-fast` | `rerank-3`、`rerank-3-lite` |
| 多语言 | 100 多种语言，包括中文 | 支持多语言 |
| 限制 | 见其 API 文档 | 上下文 32,000 token，一次最多 1,000 篇文档，查询最多 8,000 token |
| 返回 | 每篇的 `index` 和 `relevance_score` | 每篇的 `index`、`relevance_score` |

使用要点：

- 重排的延迟和费用随候选数增长。Anthropic 的说法是：重排多一些候选效果更好，少一些更快更省，要在自己的场景里找平衡。
- 结构化数据（JSON 记录）Cohere 建议先转成 YAML 字符串。
- 重排的分数可以当作“够不够相关”的阈值，低于阈值的块干脆不给模型，比硬塞前 k 个好。阈值同样要在评测集上定。
- 也可以用大模型当重排器（让它给候选打分或排序），更灵活，但更慢更贵。

## 5. 用评测集做决定

这一课所有“哪个更好”的结论，都来自那 24 条带标注的查询。生产中也应该这样：

1. 从真实日志里挑几十到几百条查询，人工标出相关的块或文档。**按类型分组**（编号类、换说法类、多跳问题……），总分会掩盖某一类完全失败的情况，本课的 BM25 换说法类只有 0.5 就是例子。
2. 每改一样东西（块大小、分词方式、融合方法、k、权重、是否重排），都重新跑一遍 Recall@k 和 MRR。
3. 调参用一半查询，汇报用另一半。

5.5 课会专门讲检索质量评测。

## 6. Anthropic 的实验结论

《Introducing Contextual Retrieval》在代码库、小说、ArXiv 论文、科学论文几个领域上做了实验，指标是 1 − Recall@20（前 20 块里没找到相关内容的比例）。最好的 embedding 配置下：

| 做法 | 检索失败率 |
|---|---|
| 只用 embedding | 5.7% |
| 加上块上下文（Contextual Embeddings） | 3.7%（降 35%） |
| 再加上块上下文的 BM25 | 2.9%（降 49%） |
| 再加重排 | 1.9%（降 67%） |

他们的总结：embedding 加 BM25 好过只用 embedding；给块加上下文提升很大；重排好过不重排；这些收益可以叠加；给模型 20 块比 10 块或 5 块好。另外他们提醒：知识库小于 20 万 token（约 500 页）时，可以直接把整个知识库放进 prompt，配合 prompt caching，不需要 RAG。

## 7. Postgres 里做混合检索

pgvector 管向量，Postgres 自带全文检索管关键词，一个数据库就能做混合检索。但有三个坑，练习都测过。

### 7.1 `'simple'` 和 `'english'` 都不切中文

`TestPGSimpleConfigDoesNotSegmentChinese`：

```
to_tsvector('simple', '网关的 WebSocket 空闲超过 30 秒')
→ '30' 'websocket' '秒' '空闲超过' '网关的'
```

连续的汉字被当成一个词。用这一列查“空闲”，30 篇文档一条都查不到。

练习的办法：在应用层用 `Tokenize` 切好 bigram，存到 `bigrams` 列，再用 `to_tsvector('simple', bigrams)` 建生成列和 GIN 索引；查询也先切词，再用 `|` 连起来交给 `to_tsquery`（`plainto_tsquery` 是 AND，长一点的问句几乎匹配不到）。另一个办法是装中文分词扩展（zhparser、pg_jieba 等），本课没有测试它们。

### 7.2 解析器会拆开编号

`TestPGParserSplitsIdentifiers`：

```
to_tsvector('simple', 'TS-999 proxy.read_timeout gateway_timeout E5041')
→ '-999' 'e5041' 'gateway' 'proxy.read' 'timeout' 'ts'
```

`TS-999` 被拆成 `ts` 和 `-999`，`gateway_timeout` 拆成两个词。纯字母数字的 `E5041` 保持完整。编号是 BM25 最大的价值所在，被拆开后精确匹配就弱了。应用层先切词能保证编号完整。

### 7.3 `ts_rank` 不是 BM25

Postgres 文档写明：两个排序函数都不使用全局信息。也就是没有 IDF，不知道一个词在整个语料里有多稀有。`TestPGTsRankIgnoresDocumentFrequency` 用和 BM25 测试一样的数据：只出现在 1 篇文档里的 `e9999` 和出现在 21 篇里的“超时”，`ts_rank` 给出的分数完全一样（都是 0.0304），“超时”出现 4 次的文档排第一。同样的数据，BM25 把含 `e9999` 的文档排第一。

所以在 Postgres 里，全文检索这一路的排序质量不如真正的 BM25（实测全文这一路 MRR 0.781，Go 版 BM25 是 0.792）。要真正的 BM25，可以在应用层算，或者用提供 BM25 的扩展或搜索引擎；Qdrant v1.20 起的全文索引也支持 BM25 打分（5.1 课）。

### 7.4 一条 SQL 的 RRF

```sql
WITH ft AS (
  SELECT id, row_number() OVER (ORDER BY ts_rank(tsv_bi, q) DESC, id) AS r
  FROM docs, to_tsquery('simple', $1) q WHERE tsv_bi @@ q
  ORDER BY r LIMIT 20
), vec AS (
  SELECT id, row_number() OVER (ORDER BY embedding <=> $2, id) AS r
  FROM docs WHERE embedding <=> $2 < 1
  ORDER BY r LIMIT 20
)
SELECT COALESCE(ft.id, vec.id) AS id,
       COALESCE(1.0 / (60 + ft.r), 0) + COALESCE(1.0 / (60 + vec.r), 0) AS score
FROM ft FULL OUTER JOIN vec ON ft.id = vec.id
ORDER BY score DESC LIMIT 5;
```

`FULL OUTER JOIN` 保留只在一路出现的文档，`COALESCE` 让缺席的那一路贡献 0。`TestPGHybridSQL`：全文这一路 Recall@5 0.833、MRR 0.781，向量 0.875 / 0.806，这条 SQL 1.000 / 0.903。`TestPGGinIndexServesFullText` 确认全文条件走了 GIN 索引。pgvector README 的混合检索一节也是这个思路：Postgres 全文检索加向量，用 RRF 或交叉编码器合并。

## 8. 练习代码导读

`projects/31-hybrid/`：

| 文件 | 内容 |
|---|---|
| `text.go` | 分词：编号完整、中文 bigram；`Identifiers`；`Bigramize` |
| `chunk.go` | 固定长度、递归、按 Markdown 标题分块；`Contextualize` |
| `bm25.go` | BM25（k1=1.2，b=0.75） |
| `dense.go` | 玩具语义模型与精确向量检索 |
| `fuse.go` | RRF（可加权）、原始分数相加、min-max 后相加 |
| `rerank.go` | `Reranker` 接口、玩具交叉打分、`Rerank` |
| `eval.go` | Recall@k、Reciprocal Rank、按类型分组评测 |
| `corpus.go` | 30 篇运维手册、同义词表、24 条带标注的查询 |
| `pg.go` | Postgres：bigram 生成列 + GIN、向量列、全文 / 向量 / 一条 SQL 的 RRF |
| `core_test.go` | 10 个纯 Go 测试 |
| `pg_test.go` | 5 个 Postgres 测试，没有 `DATABASE_URL` 时跳过 |

```
cd projects/31-hybrid
make test
DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable make test
```

## 9. 常见的坑

- **只用向量检索。** 编号、错误码、配置项、人名、产品型号这类查询会漏。
- **只用 BM25。** 换个说法就找不到。
- **把 BM25 分数和余弦直接相加。** 先归一化，或者用 RRF。
- **中文直接交给 Postgres 的 `'simple'` 或 `'english'`。** 整句话变成一个词。
- **以为 `ts_rank` 就是 BM25。** 它没有 IDF。
- **`plainto_tsquery` 查长问句。** 它是 AND，几乎什么都匹配不到。
- **块太大或太小、没有重叠、切在表格中间。** 用评测集比较。
- **块丢了上下文。** 至少拼上标题路径。
- **重排候选太少。** 召回阶段漏掉的，重排找不回来。
- **同一篇长文档的好几块占满前几名。** 按文档去重（练习 3）。
- **只看总分。** 按查询类型分组看。

## 10. 练习

### 练习 1：读懂并跑通（必做）

- `make test`，纯 Go 的 10 个测试通过；连上 pgvector 后 15 个全部通过。
- 找出 BM25 在换说法类里漏掉的 4 条查询，逐条说明原因（看 `Tokenize` 的输出和文档原文）。
- 把 RRF 的 k 分别改成 1、10、60、1000，记录 MRR 的变化并解释。
- 把 `LinearMinMax` 的 α 从 0 到 1 每隔 0.1 跑一遍，画出 MRR 曲线。

### 练习 2：调 RRF 权重，分开调和测（必做）

- 把 24 条查询按下标奇偶分成两半。
- 在前一半上网格搜索向量那一路的权重（BM25 固定为 1，候选值 0.25、0.5、1、2、4），按 MRR 选最好的。
- 在后一半上比较这个权重和等权的 MRR。
- 结果说明了什么？

### 练习 3：按文档去重和扩展上下文（选做）

- 实现 `GroupByDoc`：块级结果里每篇文档只留分数最高的一块，最多返回 k 篇文档。
- 实现 `Expand`：返回命中块和它前后各 n 块（同一篇文档内）拼起来的文本。
- 写测试：一篇长文档有好几块都提到“超时”，另一篇短文档只有一块，去重后两篇都在前 2 名里。

## 11. 自测题

1. 为什么要分块？块太大、太小各有什么问题？
2. 递归分块比固定长度分块好在哪里？
3. 什么是 Contextual Retrieval？本课最便宜的版本是怎么做的？
4. BM25 的 IDF、k1、b 分别解决什么问题？
5. 为什么向量检索会漏掉 `E5041` 这种查询？BM25 为什么会漏掉换说法的查询？
6. RRF 为什么能直接合并 BM25 和余弦相似度？k 的作用是什么？
7. 为什么不能把 BM25 分数和余弦相似度直接加权相加？
8. MRR 和 Recall@k 各衡量什么？
9. 双编码器和交叉编码器有什么区别？为什么重排只用在候选上？
10. 重排能不能弥补召回阶段的遗漏？
11. 在 Postgres 里做中文全文检索有哪些坑？
12. `ts_rank` 和 BM25 有什么区别？
13. 调融合权重时为什么要把查询分成两半？

## 12. 自测题答案

1. Embedding 模型有输入上限；一整篇长文档的向量会把很多主题平均掉，检索不准；给大模型的上下文也有限，要放最相关的片段。块太大：主题混杂、浪费上下文；块太小：丢失上下文，一句话离开前后文看不懂。
2. 递归分块优先在段落、句子边界断开，不会把一句话或一个表格切成两半；固定长度会切在任意位置。
3. 在建索引之前，给每块拼上一段说明它在整篇文档中位置和背景的文字，embedding 和 BM25 都用拼接后的文本。Anthropic 用 Claude 为每块生成 50–100 token 的说明；本课只拼上标题路径（“运维手册 > 网关 > WebSocket 保活”）。
4. IDF 让稀有词权重高、常见词权重低；k1 让词频的收益饱和，一个词重复很多次不会无限加分；b 控制文档长度的惩罚，避免长文档仅仅因为词多而占便宜。
5. 编号不在 embedding 模型擅长表达的语义里，模型不知道 `E5041` 和哪篇文档特别相关（练习的玩具模型里它干脆不贡献任何维度）。BM25 只看字面是否重合，用户换了说法、字面没有交集，就匹配不到。
6. RRF 只用每路结果中的名次，不用原始分数，所以分数范围不同也没关系。k 越大，各名次之间的分数差越小，排名靠后的结果相对更有分量；k 越小，第一名的优势越大。
7. 两种分数的范围不同（BM25 没有上界，余弦不超过 1），而且随查询变化，直接相加时大的那一路主导结果。要先归一化（min-max、DBSF），或者改用只看名次的 RRF。
8. Recall@k：前 k 个结果里找到了多少相关文档，衡量“有没有找到”；MRR：第一个相关结果名次的倒数的平均，衡量“排得靠不靠前”。
9. 双编码器分别编码查询和文档，文档向量可以提前算好建索引，快；交叉编码器把查询和文档一起处理，能看到两者之间的细节，更准，但每个“查询-文档”对都要跑一次模型，无法预先计算，只能用在召回之后的少量候选上。
10. 不能。重排只在候选里重新排序，召回阶段没进候选的文档，重排看不到。所以召回阶段的召回率是上限。
11. `'simple'`、`'english'` 配置不切中文，连续汉字被当成一个词；解析器会把带连字符、下划线的编号拆开；`plainto_tsquery` 是 AND，长查询几乎匹配不到；`ts_rank` 没有 IDF。办法：应用层先切词（bigram 或词典分词）存一列再建 tsvector，查询用 OR；或装中文分词扩展。
12. `ts_rank` 按匹配词在这篇文档里的出现频率打分（`ts_rank_cd` 再加上词之间的距离），不使用整个语料的统计信息，没有 IDF；BM25 有 IDF、词频饱和和长度归一化。
13. 在同一批查询上调参再评估，分数会偏高，看到的是“记住了这批查询”而不是真实效果。用一半调、另一半测，才能知道这个参数在没见过的查询上是否仍然更好。

## 13. 参考答案

### 练习 1

- BM25 在换说法类漏掉的 4 条（以测试输出为准）：“长连接一会儿没消息就掉线”只匹配到“连接”，排在前面的是 d15、d16；“显卡爆了跑不起来”和文档没有任何共同的 bigram；“网站打不开，提示安全连接失败”同样只匹配到“连接”；“请求太多被拒绝了”只匹配到“请求”“拒绝”这类词，排在前面的是 d11（磁盘写满拒绝写入）、d07、d21。原因都是用户的说法和文档的字面没有交集。
- 写课时实测：k 取 1、10、60、1000，MRR 都是 0.924，排序完全没变。原因是这里只有两路、每路最多 20 条，相关文档往往在两路里都排第一或第二，k 改变的是分数差距的大小，没有改变先后。路数更多、列表更长、两路排名分歧更大时，k 的影响才明显。这也说明：别花时间调 k，先保证每一路的召回。
- 写课时实测（`LinearMinMax`）：α 在 0.2–0.5 之间 MRR 都是 0.938，α=0.6 起下降，α=1.0（只看 BM25 的归一化分数）时 Recall@5 降到 0.958、MRR 0.862。注意 α=0 并不等于“只用向量”：只在 BM25 结果里出现的文档仍然进入候选，分数都是 0，靠 ID 排序打破平局，指标会被这种偶然的顺序影响。写融合代码时要想清楚“只在一路出现”的文档该怎么算分。

### 练习 2

`tune.go`：

```go
package hybrid

// TuneRRFWeights 在 train 上网格搜索两路的权重（BM25 权重固定为 1，只搜向量那一路），返回 MRR 最高的那个。
// 调参和评估必须用不同的查询，否则分数会虚高（Qdrant 文档的建议：一半调，一半测）。
func TuneRRFWeights(train []Query, grid []float64, bm *BM25, dn *DenseIndex) (best float64, bestMRR float64) {
	for _, w := range grid {
		m := Evaluate(train, "", 5, func(q string) []Hit {
			return RRF([][]Hit{bm.Search(q, 20), dn.Search(q, 20)}, 60, []float64{1, w}, 20)
		}).MRR
		if m > bestMRR {
			best, bestMRR = w, m
		}
	}
	return best, bestMRR
}

// Split 按下标奇偶把查询分成两半，保证每类查询两边都有。
func Split(qs []Query) (train, val []Query) {
	for i, q := range qs {
		if i%2 == 0 {
			train = append(train, q)
		} else {
			val = append(val, q)
		}
	}
	return
}
```

测试：

```go
package hybrid

import (
	"strings"
	"testing"
)

func TestTuneOnTrainEvaluateOnVal(t *testing.T) {
	bm, dn, _ := Indexes()
	train, val := Split(Queries)
	grid := []float64{0.25, 0.5, 1, 2, 4}
	w, trainMRR := TuneRRFWeights(train, grid, bm, dn)
	eval := func(qs []Query, w float64) float64 {
		return Evaluate(qs, "", 5, func(q string) []Hit {
			return RRF([][]Hit{bm.Search(q, 20), dn.Search(q, 20)}, 60, []float64{1, w}, 20)
		}).MRR
	}
	t.Logf("train 上最好的向量权重 %.2f（train MRR %.3f）；val 上 MRR %.3f，等权 val MRR %.3f", w, trainMRR, eval(val, w), eval(val, 1))
	if trainMRR < eval(train, 1) {
		t.Fatal("tuned weight must not be worse than equal weight on train")
	}
}
```

写课时的结果：在前一半上最好的向量权重就是 1.00（前一半 MRR 0.944），后一半上 MRR 0.903，和等权完全一样。这说明在这么小的评测集上，调权重没有带来任何收益，默认的等权就是最好的选择。这和 Qdrant 文档的建议一致：没有足够的评测数据，就别手动调权重。评测集变大、两路强弱差别明显时，再用同样的方法重新调。

### 练习 3

`group.go`：

```go
package hybrid

// GroupByDoc 把块级结果按文档去重：每篇文档只留分数最高的那一块，最多返回 k 篇。
// 不去重时，同一篇长文档的好几块会挤满前几名，别的文档被挤出去（Qdrant 的 group_by 解决的是同一个问题）。
func GroupByDoc(hits []Hit, docOf func(chunkID string) string, k int) []Hit {
	seen := map[string]bool{}
	var out []Hit
	for _, h := range hits { // hits 已按分数从高到低排好
		d := docOf(h.ID)
		if seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, Hit{d, h.Score})
		if len(out) == k {
			break
		}
	}
	return out
}

// Expand 返回命中块和它前后各 n 块拼起来的文本（同一篇文档内），给模型更完整的上下文：
// 用小块检索（准），用大块回答（全）。
func Expand(chunks []Chunk, hit int, n int) string {
	doc := chunks[hit].DocID
	var out string
	for i := max(0, hit-n); i <= min(len(chunks)-1, hit+n); i++ {
		if chunks[i].DocID == doc {
			out += chunks[i].Text
		}
	}
	return out
}
```

测试：

```go
func TestGroupByDocAndExpand(t *testing.T) {
	// 两篇文档：长文档 A 的好几块都提到“超时”，短文档 B 只有一块
	a := MarkdownChunks("A", "网关手册", runbook, 40)
	b := []Chunk{{DocID: "B", Index: 0, Text: "模型请求超时设为 120 秒，超时后重试一次。"}}
	all := append(append([]Chunk{}, a...), b...)
	ix := NewBM25()
	doc := map[string]string{}
	pos := map[string]int{}
	for i, c := range all {
		id := c.DocID + "#" + string(rune('a'+c.Index))
		ix.Add(id, c.Contextualize())
		doc[id] = c.DocID
		pos[id] = i
	}
	hits := ix.Search("超时", 10)
	grouped := GroupByDoc(hits, func(id string) string { return doc[id] }, 2)
	if len(grouped) != 2 {
		t.Fatalf("grouped %v (raw %v)", grouped, names(hits))
	}
	// 找到 WebSocket 那一块，扩展前后各一块
	for id, i := range pos {
		if strings.Contains(all[i].Text, "每 20 秒") {
			ctx := Expand(all, i, 1)
			if !strings.Contains(ctx, all[i].Text) || len([]rune(ctx)) <= len([]rune(all[i].Text)) {
				t.Fatalf("expand %s: %q", id, ctx)
			}
		}
	}
}
```

要点：结果要先按分数排好，`GroupByDoc` 才能保证每篇文档留下的是分数最高的那一块。`Expand` 是“小块检索、大块回答”：小块向量更聚焦、检索更准，给模型时再补上前后文。

练习 2 和练习 3 的代码在写课时的沙箱里跑通了（连同原有测试共 17 个，`-race` 通过）。

## 完成标准

- `make test` 通过；连上 pgvector 后 15 个测试全部通过。
- 能说出三种分块方法的区别，能解释为什么要给块加上下文。
- 能手写 BM25，说清 IDF、k1、b 的作用。
- 能用具体例子说明 BM25 和向量检索各自的盲区。
- 能实现 RRF，解释为什么不能直接相加原始分数。
- 能说清双编码器和交叉编码器的区别，以及重排为什么不能弥补召回阶段的遗漏。
- 能在 Postgres 里正确处理中文全文检索，知道 `ts_rank` 没有 IDF。
- 能用带标注的查询集、按类型分组的 Recall@k 和 MRR 来做检索方案的选择。
