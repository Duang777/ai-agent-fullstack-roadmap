package graphrag

import (
	"reflect"
	"strings"
	"testing"
)

func bm25Tool(ix *Index) SearchTool {
	return func(q string, k int) []Hit { return ix.BM25.Search(q, k) }
}

// ---------- 图索引 ----------

func TestExtractEntitiesLongestFirst(t *testing.T) {
	got := ExtractEntities("推理服务调用上游时报 E7310，调度器会转到备用集群。")
	if !reflect.DeepEqual(got, []string{"E7310", "推理服务", "调度器"}) {
		t.Fatalf("%q", got)
	}
}

func TestGraphEdgesCarrySources(t *testing.T) {
	g := BuildGraph(Corpus)
	if d := g.EdgeDocs("网关", "平台组"); !reflect.DeepEqual(d, []string{"p1"}) {
		t.Fatalf("网关-平台组 %v", d)
	}
	if d := g.EdgeDocs("E5041", "网关"); !reflect.DeepEqual(d, []string{"p3"}) {
		t.Fatalf("E5041-网关 %v", d)
	}
	// “负责人”不是实体，所以 n1–n3 这些只有泛泛描述的文档不进图
	for _, e := range g.Edges {
		for _, d := range e.Docs {
			if strings.HasPrefix(d, "n") {
				t.Fatalf("noise doc %s in graph", d)
			}
		}
	}
	t.Logf("%d 个实体，%d 条关系", len(g.Nodes), len(g.Edges))
}

func TestLouvainFindsTeams(t *testing.T) {
	ix := Build(Corpus)
	if len(ix.Levels) != 2 {
		t.Fatalf("levels %d", len(ix.Levels))
	}
	q0, q1 := Modularity(ix.Graph, ix.Levels[0]), Modularity(ix.Graph, ix.Levels[1])
	t.Logf("第 0 层 %d 个社区 Q=%.3f；第 1 层 %d 个社区 Q=%.3f", len(Members(ix.Levels[0])), q0, len(Members(ix.Levels[1])), q1)
	for i, m := range Members(ix.Levels[1]) {
		t.Logf("  社区 %d：%v", i, m)
	}
	top := ix.Levels[1]
	if len(Members(top)) != 4 || q1 <= q0 {
		t.Fatal("expected 4 communities at the top level with higher modularity")
	}
	for team, lead := range map[string]string{"平台组": "林岚", "数据组": "陈默", "模型组": "许诺", "运维组": "何川"} {
		if top[team] != top[lead] {
			t.Fatalf("%s and %s split", team, lead)
		}
	}
	// 不完美之处：发布系统由运维组维护，但它和网关、推理服务的关系更多，被分到了平台组那边
	if top["发布系统"] != top["网关"] || top["发布系统"] == top["运维组"] {
		t.Fatal("expected 发布系统 to land with 网关")
	}
}

func TestModularityBounds(t *testing.T) {
	g := BuildGraph(Corpus)
	one, single := map[string]int{}, map[string]int{}
	for i, n := range g.Nodes {
		one[n], single[n] = 0, i
	}
	if q := Modularity(g, one); q > 1e-9 || q < -1e-9 {
		t.Fatalf("all in one community should be 0, got %f", q)
	}
	if Modularity(g, single) >= 0 {
		t.Fatal("singletons should be negative")
	}
}

// ---------- 全局问题 ----------

func TestGlobalSearchCoversAllThemes(t *testing.T) {
	ix := Build(Corpus)
	q := "这个平台有哪些团队，各自负责什么？"
	base := HitIDs(ix.BM25.Search(q, 4))
	l0 := PointIDs(ix.GlobalSearch(q, 0, 1, 4, OverlapRater))
	l1 := PointIDs(ix.GlobalSearch(q, 1, 1, 4, OverlapRater))
	cb, c0, c1 := ix.ThemeCoverage(base, Themes), ix.ThemeCoverage(l0, Themes), ix.ThemeCoverage(l1, Themes)
	t.Logf("同样只给 4 篇：基线 RAG 覆盖 %.2f %v；Global 第 0 层 %.2f %v；第 1 层 %.2f %v", cb, base, c0, l0, c1, l1)
	if cb > 0.25 || c1 != 1 || c0 >= c1 {
		t.Fatal("global search on the top level should cover all four teams")
	}
}

// ---------- 多跳问题 ----------

type result struct{ support, answer, docs, calls float64 }

func evalMulti(ix *Index, run func(q string) ([]string, int)) result {
	var r result
	for _, q := range MultiHops {
		got, calls := run(q.Question)
		r.support += SupportRecall(got, q.Support)
		if ix.ContainsAnswer(got, q.Answer) {
			r.answer++
		}
		r.docs += float64(len(got))
		r.calls += float64(calls)
	}
	n := float64(len(MultiHops))
	return result{r.support / n, r.answer, r.docs / n, r.calls / n}
}

func TestSingleShotRetrievalBreaksTheChain(t *testing.T) {
	ix := Build(Corpus)
	for _, k := range []int{3, 6} {
		r := evalMulti(ix, func(q string) ([]string, int) { return HitIDs(ix.BM25.Search(q, k)), 1 })
		t.Logf("一次检索 k=%d：必需文档召回 %.3f，上下文含正确答案 %.0f/7", k, r.support, r.answer)
		if k == 3 && (r.support > 0.4 || r.answer > 3) {
			t.Fatal("k=3")
		}
	}
	// k=6 时正确答案“在”上下文里，但同时还有好几个别的负责人，链条不完整，模型只能猜
	got := HitIDs(ix.BM25.Search("E5041 报错了，负责人是谁？", 6))
	people := 0
	for _, p := range []string{"林岚", "陈默", "许诺", "何川"} {
		if ix.ContainsAnswer(got, p) {
			people++
		}
	}
	if people < 3 || SupportRecall(got, []string{"p3", "p1", "p2"}) == 1 {
		t.Fatalf("expected an ambiguous context, got %v", got)
	}
	t.Logf("k=6 时 E5041 的上下文 %v 里有 %d 个负责人", got, people)
}

func TestLocalSearchWalksTheGraph(t *testing.T) {
	ix := Build(Corpus)
	for _, b := range []int{4, 6, 8} {
		r := evalMulti(ix, func(q string) ([]string, int) { return ix.LocalSearch(q, 3, b), 1 })
		t.Logf("Local search 预算 %d 篇：必需文档召回 %.3f，含答案 %.0f/7", b, r.support, r.answer)
		if b == 8 && (r.support != 1 || r.answer != 7) {
			t.Fatal("budget 8 should cover every chain")
		}
	}
}

// ---------- Agentic RAG ----------

func TestAgentFollowsTheChain(t *testing.T) {
	ix := Build(Corpus)
	ag := Agent{Search: bm25Tool(ix), Judge: ChainJudge, Docs: ix.Docs, K: 3, MaxCalls: 4, Decompose: true}
	r := evalMulti(ix, func(q string) ([]string, int) { tr := ag.Run(q); return tr.Context, len(tr.Steps) })
	t.Logf("Agent：必需文档召回 %.3f，含答案 %.0f/7，平均 %.1f 篇、%.1f 次检索", r.support, r.answer, r.docs, r.calls)
	if r.support != 1 || r.answer != 7 {
		t.Fatal("agent should follow every chain")
	}
	tr := ag.Run("E5041 报错了，负责人是谁？")
	var qs []string
	for _, s := range tr.Steps {
		qs = append(qs, s.Query)
	}
	if !reflect.DeepEqual(qs, []string{"E5041", "网关", "平台组"}) || tr.Stopped != "enough" {
		t.Fatalf("queries %q stopped %s", qs, tr.Stopped)
	}
}

func TestNaiveJudgeStopsOnLookAlikeEvidence(t *testing.T) {
	ix := Build(Corpus)
	ag := Agent{Search: bm25Tool(ix), Judge: NaiveJudge, Docs: ix.Docs, K: 3, MaxCalls: 4}
	tr := ag.Run("E5041 报错了，负责人是谁？")
	t.Logf("宽松判断：%d 轮就停，上下文 %v", len(tr.Steps), tr.Context)
	if len(tr.Steps) != 1 || tr.Stopped != "enough" || ix.ContainsAnswer(tr.Context, "林岚") {
		t.Fatal("expected an early stop with the wrong person")
	}
}

func TestAppendRewriteDrifts(t *testing.T) {
	ix := Build(Corpus)
	ag := Agent{Search: bm25Tool(ix), Judge: ChainJudge, Docs: ix.Docs, K: 2, MaxCalls: 4, Decompose: true, Rewrite: AppendRewrite}
	tr := ag.Run("E5041 报错了，负责人是谁？")
	var qs []string
	for _, s := range tr.Steps {
		qs = append(qs, s.Query)
	}
	t.Logf("把原问题带进改写：查询 %q，上下文 %v", qs, tr.Context)
	if ix.ContainsAnswer(tr.Context, "林岚") || tr.Stopped != "enough" {
		t.Fatal("expected the chain to drift to another team")
	}
}

func TestAgentBudgetAndLoopGuard(t *testing.T) {
	ix := Build(Corpus)
	ag := Agent{Search: bm25Tool(ix), Judge: ChainJudge, Docs: ix.Docs, K: 3, MaxCalls: 1, Decompose: true}
	if tr := ag.Run("E5041 报错了，负责人是谁？"); len(tr.Steps) != 1 || tr.Stopped != "budget" {
		t.Fatalf("budget: %+v", tr)
	}
	// 工具每次都返回同一篇文档：第二轮没有新文档、没有新实体，立刻停
	same := func(q string, k int) []Hit { return []Hit{{"n2", 1}} }
	ag = Agent{Search: same, Judge: ChainJudge, Docs: ix.Docs, K: 3, MaxCalls: 10}
	if tr := ag.Run("随便问问"); len(tr.Steps) != 1 || tr.Stopped != "nothing_new" {
		t.Fatalf("loop guard: %+v", tr)
	}
}
