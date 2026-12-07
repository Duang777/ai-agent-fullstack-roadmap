package hybrid

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PGStore 把同一份语料放进 Postgres：两种全文索引（原文直接 'simple'、先切 bigram 再 'simple'）＋ pgvector 向量列。
type PGStore struct {
	Pool   *pgxpool.Pool
	Schema string
	E      *ConceptEmbedder
}

func OpenPG(ctx context.Context, url, schema string, e *ConceptEmbedder) (*PGStore, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	s := &PGStore{Pool: pool, Schema: schema, E: e}
	ddl := fmt.Sprintf(`
CREATE EXTENSION IF NOT EXISTS vector;
DROP SCHEMA IF EXISTS %[1]s CASCADE;
CREATE SCHEMA %[1]s;
CREATE TABLE %[1]s.docs (
  id        text PRIMARY KEY,
  body      text NOT NULL,
  bigrams   text NOT NULL,                                           -- 应用层切好的词，空格分隔
  tsv_raw   tsvector GENERATED ALWAYS AS (to_tsvector('simple', body)) STORED,
  tsv_bi    tsvector GENERATED ALWAYS AS (to_tsvector('simple', bigrams)) STORED,
  embedding vector(%[2]d) NOT NULL
);
CREATE INDEX docs_tsv_bi ON %[1]s.docs USING gin (tsv_bi);
CREATE INDEX docs_tsv_raw ON %[1]s.docs USING gin (tsv_raw);`, schema, e.Dim())
	if _, err := pool.Exec(ctx, ddl); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func (s *PGStore) Close(ctx context.Context) {
	s.Pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+s.Schema+" CASCADE")
	s.Pool.Close()
}

func vecLiteral(v []float32) string {
	parts := make([]string, len(v))
	for i, x := range v {
		parts[i] = strconv.FormatFloat(float64(x), 'g', -1, 32)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (s *PGStore) Insert(ctx context.Context, docs []Doc) error {
	for _, d := range docs {
		t := DocText(d)
		_, err := s.Pool.Exec(ctx, fmt.Sprintf(`INSERT INTO %s.docs (id, body, bigrams, embedding) VALUES ($1, $2, $3, $4::vector)`, s.Schema),
			d.ID, t, Bigramize(t), vecLiteral(s.E.Embed(t)))
		if err != nil {
			return err
		}
	}
	_, err := s.Pool.Exec(ctx, "ANALYZE "+s.Schema+".docs")
	return err
}

// OrQuery 把查询切词后用 | 连起来，交给 to_tsquery。plainto_tsquery 是 AND，长一点的问句几乎匹配不到任何文档；
// BM25 的语义是 OR（命中任意一个词都算分），所以这里用 OR。每个词用单引号括起来，避免被当成运算符。
func OrQuery(q string) string {
	toks := Tokenize(q)
	for i, t := range toks {
		toks[i] = "'" + strings.ReplaceAll(t, "'", "''") + "'"
	}
	return strings.Join(toks, " | ")
}

func (s *PGStore) ids(ctx context.Context, sql string, args ...any) ([]Hit, error) {
	rows, err := s.Pool.Query(ctx, strings.ReplaceAll(sql, "{t}", s.Schema+".docs"), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Hit, error) {
		var h Hit
		err := r.Scan(&h.ID, &h.Score)
		return h, err
	})
}

// FullText 用 bigram 列做全文检索，按 ts_rank 排序。
func (s *PGStore) FullText(ctx context.Context, q string, k int) ([]Hit, error) {
	if OrQuery(q) == "" {
		return nil, nil
	}
	return s.ids(ctx, `SELECT id, ts_rank(tsv_bi, q)::float8 FROM {t}, to_tsquery('simple', $1) q
	  WHERE tsv_bi @@ q ORDER BY 2 DESC, id LIMIT $2`, OrQuery(q), k)
}

// Dense 用 pgvector 做精确余弦检索（语料很小，不建 HNSW）。
func (s *PGStore) Dense(ctx context.Context, q string, k int) ([]Hit, error) {
	v := s.E.Embed(q)
	if dot(v, v) == 0 {
		return nil, nil
	}
	return s.ids(ctx, `SELECT id, (1 - (embedding <=> $1::vector))::float8 FROM {t}
	  WHERE embedding <=> $1::vector < 1   -- 相似度 > 0 才算命中，和 Go 版一致
	  ORDER BY embedding <=> $1::vector, id LIMIT $2`, vecLiteral(v), k)
}

// Hybrid 在一条 SQL 里做 RRF：两个 CTE 各自排名，FULL OUTER JOIN 合并，分数 = Σ 1/(60 + rank)。
func (s *PGStore) Hybrid(ctx context.Context, q string, k int) ([]Hit, error) {
	v := s.E.Embed(q)
	tsq := OrQuery(q)
	if tsq == "" {
		tsq = "''" // 空查询：全文这一路没有结果
	}
	return s.ids(ctx, `
WITH ft AS (
  SELECT id, row_number() OVER (ORDER BY ts_rank(tsv_bi, q) DESC, id) AS r
  FROM {t}, to_tsquery('simple', $1) q WHERE tsv_bi @@ q
  ORDER BY r LIMIT 20
), vec AS (
  SELECT id, row_number() OVER (ORDER BY embedding <=> $2::vector, id) AS r
  FROM {t} WHERE $3 AND embedding <=> $2::vector < 1   -- 相似度 > 0 才算命中，和 Go 版一致
  ORDER BY r LIMIT 20
)
SELECT COALESCE(ft.id, vec.id),
       (COALESCE(1.0 / (60 + ft.r), 0) + COALESCE(1.0 / (60 + vec.r), 0))::float8
FROM ft FULL OUTER JOIN vec ON ft.id = vec.id
ORDER BY 2 DESC, 1 LIMIT $4`, tsq, vecLiteral(v), dot(v, v) > 0, k)
}

// Lexemes 返回 to_tsvector 切出来的词，用来观察 Postgres 是怎么分词的。
func (s *PGStore) Lexemes(ctx context.Context, config, text string) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT lexeme FROM unnest(to_tsvector($1::regconfig, $2)) ORDER BY lexeme`, config, text)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
