package embedding

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
)

// 这组测试需要装了 pgvector 的 Postgres（CI 用 pgvector/pgvector:pg17 镜像）。没有 DATABASE_URL 就跳过。
var (
	pgOnce  sync.Once
	pgStore *Store
	pgErr   error
)

func store(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	pgOnce.Do(func() {
		ctx := context.Background()
		data, _ := fixture()
		pgStore, pgErr = OpenStore(ctx, url, "lesson_5_1", 64)
		if pgErr != nil {
			return
		}
		if pgErr = pgStore.Insert(ctx, data, func(id int) int { return id % 10 }); pgErr != nil {
			return
		}
		pgErr = pgStore.Exec(ctx, `CREATE INDEX items_hnsw ON {t} USING hnsw (embedding vector_cosine_ops); ANALYZE {t};`)
	})
	if pgErr != nil {
		t.Fatal(pgErr)
	}
	return pgStore
}

func TestMain(m *testing.M) {
	code := m.Run()
	if pgStore != nil {
		pgStore.Close(context.Background())
	}
	os.Exit(code)
}

func hits(ids []int) []Hit {
	out := make([]Hit, len(ids))
	for i, id := range ids {
		out[i] = Hit{ID: id}
	}
	return out
}

const knn = "SELECT id FROM {t} ORDER BY embedding <=> $1::vector LIMIT 10"

func TestPGOperatorsAndStorage(t *testing.T) {
	s := store(t)
	var l2, negIP, cos float64
	var vecSize, halfSize int
	var version string
	err := s.Pool.QueryRow(context.Background(), `
SELECT '[1,2,3]'::vector <-> '[3,1,2]', '[1,2,3]'::vector <#> '[3,1,2]', '[1,2,3]'::vector <=> '[3,1,2]',
       pg_column_size($1::vector), pg_column_size($1::vector::halfvec),
       (SELECT extversion FROM pg_extension WHERE extname = 'vector')`, Literal(make(Vec, 64))).
		Scan(&l2, &negIP, &cos, &vecSize, &halfSize, &version)
	if err != nil {
		t.Fatal(err)
	}
	a, b := Vec{1, 2, 3}, Vec{3, 1, 2}
	if !approx(l2, L2(a, b)) || negIP != -11 || !approx(cos, CosineDistance(a, b)) {
		t.Fatal(l2, negIP, cos)
	}
	// vector 每个向量 4×维数+8 字节，halfvec 2×维数+8 字节
	if vecSize != 4*64+8 || halfSize != 2*64+8 {
		t.Fatal(vecSize, halfSize)
	}
	t.Logf("pgvector %s", version)
}

func TestPGIndexOnlyForBareDistanceOperator(t *testing.T) {
	s := store(t)
	_, qs := fixture()
	ctx := context.Background()
	plan, err := s.Explain(ctx, knn, Literal(qs[0]))
	if err != nil || !strings.Contains(plan, "Index Scan using items_hnsw") {
		t.Fatalf("expected index scan:\n%s %v", plan, err)
	}
	// ORDER BY 写成表达式（1 - 距离 DESC）就用不上索引，变成全表扫描 + 排序
	plan, err = s.Explain(ctx, "SELECT id FROM {t} ORDER BY 1 - (embedding <=> $1::vector) DESC LIMIT 10", Literal(qs[0]))
	if err != nil || strings.Contains(plan, "items_hnsw") || !strings.Contains(plan, "Seq Scan") {
		t.Fatalf("expected seq scan:\n%s %v", plan, err)
	}
}

func TestPGRecallVsEfSearch(t *testing.T) {
	s := store(t)
	data, qs := fixture()
	ctx := context.Background()
	truth := func(q Vec) []Hit { return ExactTopK(data, q, 10, MetricCosine, nil) }
	for _, tc := range []struct {
		ef  string
		min float64
	}{{"10", 0.80}, {"40", 0.95}, {"100", 0.99}} {
		r := meanRecall(qs, func(q Vec) []Hit {
			ids, err := s.Query(ctx, Settings{"hnsw.ef_search": tc.ef}, knn, Literal(q))
			if err != nil {
				t.Fatal(err)
			}
			return hits(ids)
		}, truth)
		t.Logf("pgvector hnsw.ef_search=%s recall@10=%.3f", tc.ef, r)
		if r < tc.min {
			t.Fatalf("ef=%s recall %.3f", tc.ef, r)
		}
	}
	// 关掉索引扫描就是精确检索，和 Go 的暴力扫描结果完全一致
	r := meanRecall(qs[:20], func(q Vec) []Hit {
		ids, err := s.Query(ctx, Settings{"enable_indexscan": "off"}, knn, Literal(q))
		if err != nil {
			t.Fatal(err)
		}
		return hits(ids)
	}, truth)
	if r != 1 {
		t.Fatalf("exact recall %.3f", r)
	}
}

func TestPGFilteredSearchAndIterativeScan(t *testing.T) {
	s := store(t)
	data, qs := fixture()
	ctx := context.Background()
	q := "SELECT id FROM {t} WHERE category = 3 ORDER BY embedding <=> $1::vector LIMIT 10"
	short := 0
	total := 0
	// pgvector 0.8.x 默认 hnsw.iterative_scan = off；1.0（2026-12-08）起默认开启。
	// 这里显式关掉，复现 0.8.x 的默认行为，两个版本上结果一致。
	for _, v := range qs {
		ids, err := s.Query(ctx, Settings{"hnsw.iterative_scan": "off"}, q, Literal(v))
		if err != nil {
			t.Fatal(err)
		}
		total += len(ids)
		if len(ids) < 10 {
			short++
		}
	}
	t.Logf("iterative_scan=off：%d/%d 个查询不足 10 条，平均 %.2f 条", short, len(qs), float64(total)/float64(len(qs)))
	if short < len(qs)/2 {
		t.Fatalf("expected most filtered queries to come back short, got %d", short)
	}
	keep := func(id int) bool { return id%10 == 3 }
	r := meanRecall(qs, func(v Vec) []Hit {
		ids, err := s.Query(ctx, Settings{"hnsw.iterative_scan": "strict_order"}, q, Literal(v))
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) != 10 {
			t.Fatalf("iterative scan returned %d", len(ids))
		}
		return hits(ids)
	}, func(v Vec) []Hit { return ExactTopK(data, v, 10, MetricCosine, keep) })
	t.Logf("iterative_scan=strict_order recall@10=%.3f", r)
	if r < 0.9 {
		t.Fatalf("recall %.3f", r)
	}
}

func TestPGBinaryQuantizationWithRerank(t *testing.T) {
	s := store(t)
	data, qs := fixture()
	ctx := context.Background()
	if err := s.Exec(ctx, `CREATE INDEX IF NOT EXISTS items_bq ON {t} USING hnsw ((binary_quantize(embedding)::bit(64)) bit_hamming_ops)`); err != nil {
		t.Fatal(err)
	}
	truth := func(q Vec) []Hit { return ExactTopK(data, q, 10, MetricCosine, nil) }
	run := func(sql string) float64 {
		return meanRecall(qs, func(v Vec) []Hit {
			ids, err := s.Query(ctx, Settings{"hnsw.ef_search": "200"}, sql, Literal(v))
			if err != nil {
				t.Fatal(err)
			}
			return hits(ids)
		}, truth)
	}
	only := run(`SELECT id FROM {t} ORDER BY binary_quantize(embedding)::bit(64) <~> binary_quantize($1::vector) LIMIT 10`)
	rerank := run(`SELECT id FROM (
  SELECT id, embedding FROM {t} ORDER BY binary_quantize(embedding)::bit(64) <~> binary_quantize($1::vector) LIMIT 200
) c ORDER BY embedding <=> $1::vector LIMIT 10`)
	t.Logf("pgvector binary 只用汉明距离 %.3f；取 200 个再按原向量精排 %.3f", only, rerank)
	if only > 0.6 || rerank < 0.85 {
		t.Fatal(only, rerank)
	}
	plan, _ := s.Explain(ctx, `SELECT id FROM {t} ORDER BY binary_quantize(embedding)::bit(64) <~> binary_quantize($1::vector) LIMIT 10`, Literal(qs[0]))
	if !strings.Contains(plan, "items_bq") {
		t.Fatalf("binary index not used:\n%s", plan)
	}
}

func TestPGZeroVectorIsNotInCosineIndex(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	if err := s.Exec(ctx, `INSERT INTO {t} (id, category, embedding) VALUES (99999, 9, array_fill(0, ARRAY[64])::vector) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	defer s.Exec(ctx, `DELETE FROM {t} WHERE id = 99999`)
	q := "SELECT id FROM {t} WHERE category = 9 ORDER BY embedding <=> $1::vector LIMIT 1000"
	_, qs := fixture()
	viaIndex, err := s.Query(ctx, Settings{"enable_seqscan": "off", "hnsw.iterative_scan": "relaxed_order", "hnsw.ef_search": "1000"}, q, Literal(qs[0]))
	if err != nil {
		t.Fatal(err)
	}
	exact, err := s.Query(ctx, Settings{"enable_indexscan": "off"}, q, Literal(qs[0]))
	if err != nil {
		t.Fatal(err)
	}
	contains := func(ids []int) bool {
		for _, id := range ids {
			if id == 99999 {
				return true
			}
		}
		return false
	}
	if contains(viaIndex) || !contains(exact) {
		t.Fatalf("index has zero vector: %v, exact has it: %v", contains(viaIndex), contains(exact))
	}
}
