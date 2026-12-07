package hybrid

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func names(hs []Hit) []string {
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = h.ID
	}
	return out
}

// ---------- 分词 ----------

func TestTokenizeKeepsIdentifiersAndBigramsChinese(t *testing.T) {
	got := Tokenize("网关返回 E5041，见 proxy.read_timeout 和 TS-999。超")
	want := []string{"网关", "关返", "返回", "e5041", "见", "proxy.read_timeout", "和", "ts-999", "超"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	if ids := Identifiers("E4011 登录过期 proxy.read_timeout ok"); !reflect.DeepEqual(ids, []string{"e4011", "proxy.read_timeout"}) {
		t.Fatalf("identifiers %q", ids)
	}
}

// ---------- 分块 ----------

const runbook = `运维手册总览，按组件分节。

# 网关

网关负责鉴权、限流和转发。所有外部请求都先到这里。

## 上游超时

上游在 proxy.read_timeout 内没有响应就返回 E5041，默认 60 秒。先看上游延迟，再考虑调大配置。

## WebSocket 保活

空闲超过 30 秒没有任何帧就断开。客户端每 20 秒发一次 ping。

# 数据库

## 连接池

pgxpool 的 max_conns 默认取 4 和 CPU 核数中较大的那个。连接耗尽时请求会排队，数据库重启后连接会断开并自动重连。
`

func TestFixedChunksOverlap(t *testing.T) {
	text := strings.Repeat("一二三四五六七八九十", 5) // 50 个字
	cs := FixedChunks("d", text, 20, 5)
	if len(cs) != 3 {
		t.Fatalf("chunks %d", len(cs))
	}
	for i := 1; i < len(cs); i++ {
		prev, cur := []rune(cs[i-1].Text), []rune(cs[i].Text)
		if string(prev[len(prev)-5:]) != string(cur[:5]) {
			t.Fatalf("chunk %d does not overlap previous by 5", i)
		}
	}
	if cs[len(cs)-1].End != 50 {
		t.Fatal("last chunk must reach the end")
	}
}

func TestRecursiveChunksStayUnderSizeAndCutAtBoundaries(t *testing.T) {
	cs := RecursiveChunks("d", runbook, 60, DefaultSeparators)
	var joined strings.Builder
	atBoundary := 0
	for _, c := range cs {
		if n := len([]rune(c.Text)); n > 60 {
			t.Fatalf("chunk %d has %d runes", c.Index, n)
		}
		if string([]rune(runbook)[c.Start:c.End]) != c.Text {
			t.Fatalf("offsets of chunk %d do not map back", c.Index)
		}
		for _, sep := range DefaultSeparators {
			if strings.HasSuffix(c.Text, sep) {
				atBoundary++
				break
			}
		}
		joined.WriteString(c.Text)
	}
	if joined.String() != runbook {
		t.Fatal("chunks must concatenate back to the original")
	}
	if atBoundary < len(cs)-1 {
		t.Fatalf("only %d of %d chunks end at a separator", atBoundary, len(cs))
	}
	// 对照：固定长度切分几乎都会切在句子中间
	mid := 0
	for _, c := range FixedChunks("d", runbook, 60, 0) {
		if !strings.HasSuffix(c.Text, "\n") && !strings.HasSuffix(c.Text, "。") {
			mid++
		}
	}
	t.Logf("递归切分 %d 块，%d 块在分隔符处结束；固定长度切分有 %d 块断在句子中间", len(cs), atBoundary, mid)
}

func TestMarkdownChunksCarryHeadingPath(t *testing.T) {
	cs := MarkdownChunks("runbook", "运维手册", runbook, 80)
	var ws *Chunk
	for i := range cs {
		if strings.Contains(cs[i].Text, "每 20 秒") {
			ws = &cs[i]
		}
		if string([]rune(runbook)[cs[i].Start:cs[i].End]) != cs[i].Text {
			t.Fatalf("offsets of chunk %d do not map back:\n%q\n%q", i, string([]rune(runbook)[cs[i].Start:cs[i].End]), cs[i].Text)
		}
	}
	if ws == nil || !reflect.DeepEqual(ws.Headings, []string{"运维手册", "网关", "WebSocket 保活"}) {
		t.Fatalf("headings %+v", ws)
	}
	if !strings.HasPrefix(ws.Contextualize(), "运维手册 > 网关 > WebSocket 保活\n") {
		t.Fatal(ws.Contextualize())
	}
}

func TestContextualizedChunksAreFindableByHeadingWords(t *testing.T) {
	cs := MarkdownChunks("runbook", "运维手册", runbook, 80)
	plain, ctx := NewBM25(), NewBM25()
	target := ""
	for _, c := range cs {
		id := c.DocID + "#" + string(rune('a'+c.Index))
		plain.Add(id, c.Text)
		ctx.Add(id, c.Contextualize())
		if strings.Contains(c.Text, "每 20 秒") {
			target = id
		}
	}
	q := "WebSocket 保活"
	if got := plain.Search(q, 3); len(got) > 0 && got[0].ID == target {
		t.Fatalf("plain chunk should not be found: %v", names(got))
	}
	if got := ctx.Search(q, 3); len(got) == 0 || got[0].ID != target {
		t.Fatalf("contextualized chunk should rank first: %v", names(got))
	}
}

// ---------- BM25 ----------

func TestBM25RareTermsSaturationAndLength(t *testing.T) {
	ix := NewBM25()
	for i := 0; i < 20; i++ {
		ix.Add("common"+string(rune('a'+i)), "超时 网关 说明")
	}
	ix.Add("A", "超时 超时 超时 超时 网关")
	ix.Add("B", "e9999 说明 网关 文档")
	got := ix.Search("超时 e9999", 3)
	if got[0].ID != "B" {
		t.Fatalf("rare term should win: %v", names(got))
	}
	if ix.IDF("e9999") < 5*ix.IDF("超时") {
		t.Fatalf("idf rare %.3f common %.3f", ix.IDF("e9999"), ix.IDF("超时"))
	}
	// 词频饱和：出现 10 次的分数远不到出现 1 次的 10 倍
	s := NewBM25()
	s.Add("one", "超时 a b c d e f g h i")
	s.Add("ten", strings.Repeat("超时 ", 10))
	s.Add("none", "其它 内容")
	h := map[string]float64{}
	for _, x := range s.Search("超时", 3) {
		h[x.ID] = x.Score
	}
	if r := h["ten"] / h["one"]; r > 2.5 {
		t.Fatalf("tf saturation ratio %.2f", r)
	}
}

// ---------- 两路检索各有所长 ----------

func TestEachRetrieverHasBlindSpots(t *testing.T) {
	bm, dn, _ := Indexes()
	bmS := func(q string) []Hit { return bm.Search(q, 20) }
	dnS := func(q string) []Hit { return dn.Search(q, 20) }
	bid, bpara := Evaluate(Queries, "id", 5, bmS), Evaluate(Queries, "para", 5, bmS)
	did, dpara := Evaluate(Queries, "id", 5, dnS), Evaluate(Queries, "para", 5, dnS)
	t.Logf("BM25  编号类 R@5=%.3f 换说法类 R@5=%.3f", bid.Recall, bpara.Recall)
	t.Logf("向量  编号类 R@5=%.3f 换说法类 R@5=%.3f", did.Recall, dpara.Recall)
	if bid.Recall != 1 || bpara.Recall > 0.6 || dpara.Recall != 1 || did.Recall > 0.7 {
		t.Fatal("expected BM25 to win on identifiers and dense to win on paraphrases")
	}
	// 典型例子：纯错误码，向量一个结果都没有
	if len(dn.Search("E5041", 5)) != 0 || names(bm.Search("E5041", 1))[0] != "d01" {
		t.Fatal("E5041")
	}
}

// ---------- 融合 ----------

func TestRRFMath(t *testing.T) {
	a := []Hit{{"x", 9}, {"both", 8}}
	b := []Hit{{"y", 0.9}, {"both", 0.8}}
	got := RRF([][]Hit{a, b}, 60, nil, 3)
	if got[0].ID != "both" || math.Abs(got[0].Score-2.0/62) > 1e-12 {
		t.Fatalf("%v", got)
	}
	// 权重：第一路权重 3 时，它的第 3 名和第二路的第 1 名打平（k=0 时最明显）
	w := RRF([][]Hit{{{"a1", 1}, {"a2", 1}, {"a3", 1}}, {{"b1", 1}}}, 0, []float64{3, 1}, 4)
	sc := map[string]float64{}
	for _, h := range w {
		sc[h.ID] = h.Score
	}
	if sc["a3"] != sc["b1"] {
		t.Fatalf("weighted rrf %v", w)
	}
}

func TestHybridFusionMethods(t *testing.T) {
	bm, dn, _ := Indexes()
	both := func(q string) ([]Hit, []Hit) { return bm.Search(q, 20), dn.Search(q, 20) }
	rrf := func(q string) []Hit { a, b := both(q); return RRF([][]Hit{a, b}, 60, nil, 20) }
	raw := func(q string) []Hit { a, b := both(q); return LinearRaw(a, b, 0.5, 20) }
	mm := func(q string) []Hit { a, b := both(q); return LinearMinMax(a, b, 0.5, 20) }
	single := map[string]Metrics{
		"bm25":  Evaluate(Queries, "", 5, func(q string) []Hit { return bm.Search(q, 20) }),
		"dense": Evaluate(Queries, "", 5, func(q string) []Hit { return dn.Search(q, 20) }),
	}
	r, rw, m := Evaluate(Queries, "", 5, rrf), Evaluate(Queries, "", 5, raw), Evaluate(Queries, "", 5, mm)
	t.Logf("全部 24 条：BM25 R@5=%.3f MRR=%.3f；向量 %.3f/%.3f；RRF %.3f/%.3f；原始分数相加 %.3f/%.3f；min-max 后相加 %.3f/%.3f",
		single["bm25"].Recall, single["bm25"].MRR, single["dense"].Recall, single["dense"].MRR, r.Recall, r.MRR, rw.Recall, rw.MRR, m.Recall, m.MRR)
	if r.Recall != 1 || r.MRR <= single["bm25"].MRR || r.MRR <= single["dense"].MRR {
		t.Fatal("RRF should beat both single retrievers")
	}
	// 原始分数直接相加：BM25 分数大，换说法类查询被它带偏
	if p := Evaluate(Queries, "para", 5, raw); p.Recall >= 1 {
		t.Fatalf("raw linear para recall %.3f", p.Recall)
	}
	if p := Evaluate(Queries, "para", 5, mm); p.Recall != 1 {
		t.Fatalf("min-max para recall %.3f", p.Recall)
	}
}

// ---------- 重排 ----------

func TestRerankFixesTopPositions(t *testing.T) {
	bm, dn, text := Indexes()
	rrf := func(q string) []Hit { return RRF([][]Hit{bm.Search(q, 20), dn.Search(q, 20)}, 60, nil, 20) }
	rr := ToyCrossScorer{E: dn.E}
	reranked := func(q string) []Hit { return Rerank(rr, q, rrf(q), func(id string) string { return text[id] }, 5) }
	before, after := Evaluate(Queries, "", 5, rrf), Evaluate(Queries, "", 5, reranked)
	t.Logf("RRF MRR=%.3f → 重排后 MRR=%.3f（R@5 %.3f → %.3f）", before.MRR, after.MRR, before.Recall, after.Recall)
	if after.MRR <= before.MRR || after.Recall < before.Recall {
		t.Fatal("rerank should improve MRR without losing recall")
	}
	// 重排只能在候选里挑：候选里没有，重排也找不回来
	onlyDense := func(q string) []Hit {
		return Rerank(rr, q, dn.Search(q, 20), func(id string) string { return text[id] }, 5)
	}
	if m := Evaluate(Queries, "id", 5, onlyDense); m.Recall >= 1 {
		t.Fatalf("rerank over dense-only candidates cannot recover missing docs, got %.3f", m.Recall)
	}
}
