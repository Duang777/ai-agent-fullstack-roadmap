package hybrid

import (
	"context"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

// 需要装了 pgvector 的 Postgres（CI 用 pgvector/pgvector:pg17）。没有 DATABASE_URL 就跳过。
var (
	pgOnce sync.Once
	pgS    *PGStore
	pgErr  error
)

func pgStore(t *testing.T) *PGStore {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	pgOnce.Do(func() {
		ctx := context.Background()
		pgS, pgErr = OpenPG(ctx, url, "lesson_5_2", NewConceptEmbedder(Lexicon))
		if pgErr == nil {
			pgErr = pgS.Insert(ctx, Corpus)
		}
	})
	if pgErr != nil {
		t.Fatal(pgErr)
	}
	return pgS
}

func TestMain(m *testing.M) {
	code := m.Run()
	if pgS != nil {
		pgS.Close(context.Background())
	}
	os.Exit(code)
}

func TestPGSimpleConfigDoesNotSegmentChinese(t *testing.T) {
	s := pgStore(t)
	ctx := context.Background()
	lex, err := s.Lexemes(ctx, "simple", "网关的 WebSocket 空闲超过 30 秒")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("to_tsvector('simple', ...) = %q", lex)
	if !slices.Contains(lex, "网关的") || !slices.Contains(lex, "空闲超过") {
		t.Fatalf("expected whole Chinese runs as single lexemes: %q", lex)
	}
	// 原文列查“空闲”：一条都查不到；bigram 列能查到 d04
	var raw int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM lesson_5_2.docs WHERE tsv_raw @@ to_tsquery('simple', '空闲')`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	bi, err := s.FullText(ctx, "空闲", 5)
	if err != nil {
		t.Fatal(err)
	}
	if raw != 0 || len(bi) == 0 || bi[0].ID != "d04" {
		t.Fatalf("raw=%d bigram=%v", raw, names(bi))
	}
}

func TestPGParserSplitsIdentifiers(t *testing.T) {
	s := pgStore(t)
	lex, err := s.Lexemes(context.Background(), "simple", "TS-999 proxy.read_timeout gateway_timeout E5041")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%q", lex)
	// 连字符和下划线会把编号拆开；E5041 这种纯字母数字保持完整
	for _, want := range []string{"ts", "-999", "proxy.read", "timeout", "gateway", "e5041"} {
		if !slices.Contains(lex, want) {
			t.Fatalf("missing %q in %q", want, lex)
		}
	}
	if slices.Contains(lex, "ts-999") || slices.Contains(lex, "proxy.read_timeout") {
		t.Fatal("identifier kept whole unexpectedly")
	}
}

func TestPGTsRankIgnoresDocumentFrequency(t *testing.T) {
	s := pgStore(t)
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
CREATE TEMP TABLE idf_demo (id text, tsv tsvector) ON COMMIT DROP;
INSERT INTO idf_demo SELECT 'common' || g, to_tsvector('simple', '超时 网关 说明') FROM generate_series(1, 20) g;
INSERT INTO idf_demo VALUES ('A', to_tsvector('simple', '超时 超时 超时 超时 网关')),
                            ('B', to_tsvector('simple', 'e9999 说明 网关 文档'));`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, ts_rank(tsv, q) FROM idf_demo, to_tsquery('simple', '超时 | e9999') q
		  WHERE tsv @@ q ORDER BY 2 DESC, id`)
		if err != nil {
			return err
		}
		type row struct {
			ID   string
			Rank float32
		}
		rs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
		if err != nil {
			return err
		}
		rank := map[string]float32{}
		for _, r := range rs {
			rank[r.ID] = r.Rank
		}
		t.Logf("ts_rank：A=%.4f B=%.4f common1=%.4f", rank["A"], rank["B"], rank["common1"])
		// 只出现在 1 篇文档里的 e9999，和出现在 21 篇里的“超时”，ts_rank 给的分一样：它不看全局统计
		if rs[0].ID != "A" || rank["B"] != rank["common1"] {
			t.Fatalf("unexpected ranks %+v", rs)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// 同样的数据，BM25 把 B 排第一（TestBM25RareTermsSaturationAndLength）
}

func TestPGHybridSQL(t *testing.T) {
	s := pgStore(t)
	ctx := context.Background()
	run := func(f func(context.Context, string, int) ([]Hit, error)) func(string) []Hit {
		return func(q string) []Hit {
			hs, err := f(ctx, q, 20)
			if err != nil {
				t.Fatal(err)
			}
			return hs
		}
	}
	ft := Evaluate(Queries, "", 5, run(s.FullText))
	dn := Evaluate(Queries, "", 5, run(s.Dense))
	hy := Evaluate(Queries, "", 5, run(s.Hybrid))
	t.Logf("Postgres：全文 R@5=%.3f MRR=%.3f；向量 %.3f/%.3f；一条 SQL 的 RRF %.3f/%.3f", ft.Recall, ft.MRR, dn.Recall, dn.MRR, hy.Recall, hy.MRR)
	if hy.Recall != 1 || hy.MRR <= ft.MRR || hy.MRR <= dn.MRR {
		t.Fatal("hybrid should beat both")
	}
	// 向量这一路和 Go 版是同一个玩具模型、同样的精确检索，指标应当一致（同分时顺序可能不同，所以比指标不比顺序）
	_, gdn, _ := Indexes()
	g := Evaluate(Queries, "", 5, func(q string) []Hit { return gdn.Search(q, 20) })
	if math.Abs(g.Recall-dn.Recall) > 1e-9 || math.Abs(g.MRR-dn.MRR) > 1e-9 {
		t.Fatalf("pg dense %+v go dense %+v", dn, g)
	}
}

func TestPGGinIndexServesFullText(t *testing.T) {
	s := pgStore(t)
	ctx := context.Background()
	var plan []string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `EXPLAIN SELECT id FROM lesson_5_2.docs WHERE tsv_bi @@ to_tsquery('simple', $1)`, OrQuery("E5041 超时"))
		if err != nil {
			return err
		}
		plan, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(plan, "\n"), "docs_tsv_bi") {
		t.Fatalf("GIN index not used:\n%s", strings.Join(plan, "\n"))
	}
}
