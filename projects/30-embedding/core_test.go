package embedding

import (
	"math"
	"sort"
	"sync"
	"testing"
)

// 5000 个 64 维向量 + 100 个查询，和 pg_test.go 用同一份数据。
var (
	fixtureOnce sync.Once
	fData, fQs  []Vec
)

func fixture() ([]Vec, []Vec) {
	fixtureOnce.Do(func() {
		all := Clustered(5100, 64, 50, 0.15, 1)
		fData, fQs = all[:5000], all[5000:]
	})
	return fData, fQs
}

func meanRecall(qs []Vec, search func(Vec) []Hit, truth func(Vec) []Hit) float64 {
	var r float64
	for _, q := range qs {
		r += Recall(search(q), truth(q))
	}
	return r / float64(len(qs))
}

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// ---------- 距离 ----------

func TestDistanceValuesMatchPgvectorDocs(t *testing.T) {
	a, b := Vec{1, 2, 3}, Vec{3, 1, 2}
	// 和 pg_test.go 里 pgvector 算出来的值对照：<-> = √6，<#> = -11，<=> = 1 - 11/14
	if !approx(L2(a, b), math.Sqrt(6)) || !approx(MetricNegDot(a, b), -11) || !approx(CosineDistance(a, b), 3.0/14) {
		t.Fatal(L2(a, b), MetricNegDot(a, b), CosineDistance(a, b))
	}
	if !math.IsNaN(CosineDistance(Vec{0, 0, 0}, a)) {
		t.Fatal("zero vector has no direction")
	}
}

func TestNormalizedVectorsRankTheSameUnderAllThreeMetrics(t *testing.T) {
	data, qs := fixture()
	for _, q := range qs[:20] {
		c := IDs(ExactTopK(data, q, 10, MetricCosine, nil))
		d := IDs(ExactTopK(data, q, 10, MetricNegDot, nil))
		l := IDs(ExactTopK(data, q, 10, MetricL2, nil))
		if !equalInts(c, d) || !equalInts(c, l) {
			t.Fatalf("cos %v dot %v l2 %v", c, d, l)
		}
	}
	// 原因：单位向量之间 ‖a-b‖² = 2 - 2·cos
	a, b := data[0], data[1]
	if !approx(L2(a, b)*L2(a, b), 2-2*Dot(a, b)) {
		t.Fatal("identity")
	}
}

func TestUnnormalizedInnerProductFavoursLongVectors(t *testing.T) {
	q := Vec{1, 0}
	near := Vec{0.9, 0.1} // 方向几乎一样，但短
	long := Vec{3, 3}     // 方向差 45°，但长
	data := []Vec{near, long}
	if ExactTopK(data, q, 1, MetricCosine, nil)[0].ID != 0 {
		t.Fatal("cosine should pick near")
	}
	if ExactTopK(data, q, 1, MetricNegDot, nil)[0].ID != 1 {
		t.Fatal("inner product should pick long")
	}
}

func TestTruncationBreaksUnitLengthUntilRenormalized(t *testing.T) {
	data, _ := fixture()
	v := data[0]
	cut := Truncate(v, 16, false)
	if n := Norm(cut); n > 0.9 {
		t.Fatalf("norm after truncation = %.3f, expected well below 1", n)
	}
	if n := Norm(Truncate(v, 16, true)); !approx(n, 1) {
		t.Fatalf("renormalized norm = %f", n)
	}
	// 截断不归一化时，内积排序和余弦排序会不一致
	trunc := make([]Vec, 500)
	for j := range trunc {
		trunc[j] = Truncate(data[j], 16, false)
	}
	diff := 0
	for i := 0; i < 50; i++ {
		qq := Truncate(data[1000+i], 16, false)
		if !equalInts(IDs(ExactTopK(trunc, qq, 10, MetricNegDot, nil)), IDs(ExactTopK(trunc, qq, 10, MetricCosine, nil))) {
			diff++
		}
	}
	if diff == 0 {
		t.Fatal("expected inner-product and cosine rankings to disagree on unnormalized truncated vectors")
	}
	t.Logf("%d/50 queries rank differently", diff)
}

// ---------- 精确检索 ----------

func TestExactTopKMatchesFullSort(t *testing.T) {
	data, qs := fixture()
	q := qs[0]
	all := make([]Hit, len(data))
	for i, v := range data {
		all[i] = Hit{i, CosineDistance(v, q)}
	}
	sort.Slice(all, func(i, j int) bool { return less(all[i], all[j]) })
	if !equalInts(IDs(ExactTopK(data, q, 10, MetricCosine, nil)), IDs(all[:10])) {
		t.Fatal("mismatch")
	}
}

// ---------- HNSW ----------

var (
	hnswOnce sync.Once
	hnswIx   *HNSW
)

func builtHNSW() *HNSW {
	hnswOnce.Do(func() {
		data, _ := fixture()
		hnswIx = NewHNSW(16, 64, MetricCosine, 7) // pgvector 的默认值：m=16，ef_construction=64
		for _, v := range data {
			hnswIx.Add(v)
		}
	})
	return hnswIx
}

func TestHNSWRecallAndCostGrowWithEfSearch(t *testing.T) {
	data, qs := fixture()
	h := builtHNSW()
	truth := func(q Vec) []Hit { return ExactTopK(data, q, 10, MetricCosine, nil) }
	var prevR float64
	prevV := 0
	for _, tc := range []struct {
		ef  int
		min float64
	}{{10, 0.80}, {40, 0.95}, {100, 0.99}} {
		h.EfSearch = tc.ef
		visits := 0
		r := meanRecall(qs, func(q Vec) []Hit { hs, v := h.Search(q, 10); visits += v; return hs }, truth)
		visits /= len(qs)
		t.Logf("ef_search=%d recall@10=%.3f 平均算距离 %d 次（暴力扫描要 %d 次）", tc.ef, r, visits, len(data))
		if r < tc.min || r < prevR || visits <= prevV {
			t.Fatalf("ef=%d recall=%.3f visits=%d", tc.ef, r, visits)
		}
		prevR, prevV = r, visits
	}
	if prevV > len(data)/5 {
		t.Fatalf("ef=100 still visits %d of %d", prevV, len(data))
	}
	h.EfSearch = 40
}

func TestHNSWLayersShrinkGeometrically(t *testing.T) {
	h := builtHNSW()
	count := map[int]int{}
	for _, l := range h.levels {
		for i := 0; i <= l; i++ {
			count[i]++
		}
	}
	// 每升一层，点数大约是下一层的 1/M
	if count[0] != h.Len() || count[1] < h.Len()/32 || count[1] > h.Len()/8 {
		t.Fatalf("layer sizes %v", count)
	}
	t.Logf("各层点数 %v", count)
}

func TestPostFilteringLosesResultsIterativeScanFixesIt(t *testing.T) {
	data, qs := fixture()
	h := builtHNSW()
	h.EfSearch = 40
	keep := func(id int) bool { return id%10 == 3 } // 只命中 10% 的行
	total := 0
	for _, q := range qs {
		total += len(h.SearchPostFilter(q, 10, keep))
	}
	avg := float64(total) / float64(len(qs))
	t.Logf("后过滤平均只返回 %.2f 条（要 10 条）", avg)
	if avg > 6 {
		t.Fatalf("avg %.2f", avg)
	}
	truth := func(q Vec) []Hit { return ExactTopK(data, q, 10, MetricCosine, keep) }
	r := meanRecall(qs, func(q Vec) []Hit {
		got := h.SearchIterative(q, 10, keep, 2000)
		if len(got) != 10 {
			t.Fatalf("iterative returned %d", len(got))
		}
		return got
	}, truth)
	if r < 0.85 {
		t.Fatalf("iterative recall %.3f", r)
	}
}

// ---------- 量化 ----------

func TestInt8KeepsRecallAtQuarterTheMemory(t *testing.T) {
	data, qs := fixture()
	ix := NewInt8Index(data)
	r := meanRecall(qs, func(q Vec) []Hit { return ix.TopK(q, 10) },
		func(q Vec) []Hit { return ExactTopK(data, q, 10, MetricCosine, nil) })
	t.Logf("int8 recall@10=%.3f，%d 字节（float32 是 %d）", r, ix.Bytes(), len(data)*64*4)
	if r < 0.95 || ix.Bytes()*4 != len(data)*64*4 {
		t.Fatal(r, ix.Bytes())
	}
}

func TestBinaryQuantizationNeedsRerank(t *testing.T) {
	data, qs := fixture()
	ix := NewBinaryIndex(data)
	truth := func(q Vec) []Hit { return ExactTopK(data, q, 10, MetricCosine, nil) }
	only := meanRecall(qs, func(q Vec) []Hit { return ix.TopK(q, 10) }, truth)
	re40 := meanRecall(qs, func(q Vec) []Hit { return Rerank(data, q, ix.TopK(q, 40), 10, MetricCosine) }, truth)
	re200 := meanRecall(qs, func(q Vec) []Hit { return Rerank(data, q, ix.TopK(q, 200), 10, MetricCosine) }, truth)
	t.Logf("binary 只用汉明距离 %.3f；取 40 个再精排 %.3f；取 200 个再精排 %.3f；%d 字节", only, re40, re200, ix.Bytes())
	if !(only < 0.5 && re40 > only && re200 > re40 && re200 > 0.9) {
		t.Fatal(only, re40, re200)
	}
	if ix.Bytes()*32 != len(data)*64*4 {
		t.Fatal(ix.Bytes())
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
