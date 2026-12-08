package graphrag

import (
	"math"
	"sort"
	"strings"
)

// Index 是建好的全部索引：BM25（基线 RAG 和 Agent 的检索工具）、实体图、社区层次。
type Index struct {
	Docs   map[string]string
	BM25   *BM25
	Graph  *Graph
	Levels []map[string]int
}

func Build(docs []Doc) *Index {
	ix := &Index{Docs: map[string]string{}, BM25: NewBM25()}
	for _, d := range docs {
		ix.Docs[d.ID] = d.Text
		ix.BM25.Add(d.ID, d.Text)
	}
	ix.Graph = BuildGraph(docs)
	ix.Levels = Louvain(ix.Graph)
	return ix
}

// ---------- 社区报告 ----------

// Report 是一个社区的报告。GraphRAG 用 LLM 为每个社区写报告（标题、摘要、要点、重要性评分）；
// 这里直接用社区内部关系的出处原文当“要点”，不调用模型。
type Report struct {
	Community int
	Title     string   // 社区里度最高的实体
	Members   []string // 社区成员
	Points    []string // 文档 ID：社区内部关系的出处
}

func (ix *Index) Reports(level int) []Report {
	comm := ix.Levels[level]
	members := Members(comm)
	out := make([]Report, len(members))
	for c, ms := range members {
		r := Report{Community: c, Members: ms}
		best := -1.0
		for _, m := range ms {
			if d := ix.Graph.Degree(m); d > best {
				best, r.Title = d, m
			}
		}
		seen := map[string]bool{}
		for _, e := range sortedEdges(ix.Graph) {
			if comm[e.A] == c && comm[e.B] == c {
				for _, d := range e.Docs {
					if !seen[d] {
						seen[d] = true
						r.Points = append(r.Points, d)
					}
				}
			}
		}
		sort.Strings(r.Points)
		out[c] = r
	}
	return out
}

func sortedEdges(g *Graph) []*Edge {
	es := make([]*Edge, 0, len(g.Edges))
	for _, e := range g.Edges {
		es = append(es, e)
	}
	sort.Slice(es, func(i, j int) bool {
		if es[i].A != es[j].A {
			return es[i].A < es[j].A
		}
		return es[i].B < es[j].B
	})
	return es
}

// ---------- Global search：map-reduce ----------

// Point 是 map 阶段给出的一个要点和它的重要性评分。
type Point struct {
	Doc    string
	Rating float64
}

// Rater 给 (问题, 要点) 打重要性分。GraphRAG 的 map 阶段由 LLM 读社区报告、列要点、给每个要点打 0–100 分。
type Rater func(question, text string) float64

// OverlapRater 是练习用的打分器：问题和要点共有的词数（按 Tokenize）。
func OverlapRater(question, text string) float64 {
	q := map[string]bool{}
	for _, t := range Tokenize(question) {
		q[t] = true
	}
	var s float64
	seen := map[string]bool{}
	for _, t := range Tokenize(text) {
		if q[t] && !seen[t] {
			s++
			seen[t] = true
		}
	}
	return s
}

// GlobalSearch：map 阶段每个社区各自给出最多 perCommunity 个要点，reduce 阶段把所有要点按分数排序，
// 取前 budget 个作为最终上下文。和普通检索的区别是：每个社区都先“发言”，再统一筛选。
func (ix *Index) GlobalSearch(question string, level, perCommunity, budget int, rate Rater) []Point {
	var all []Point
	for _, r := range ix.Reports(level) {
		var ps []Point
		for _, d := range r.Points {
			if s := rate(question, ix.Docs[d]); s > 0 {
				ps = append(ps, Point{d, s})
			}
		}
		sortPoints(ps)
		all = append(all, ps[:min(perCommunity, len(ps))]...)
	}
	sortPoints(all)
	return all[:min(budget, len(all))]
}

func sortPoints(ps []Point) {
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].Rating != ps[j].Rating {
			return ps[i].Rating > ps[j].Rating
		}
		return ps[i].Doc < ps[j].Doc
	})
}

// ---------- Local search：从问题里的实体出发，沿图扩展 ----------

// LocalSearch 找出问题里提到的实体，沿图走 hops 步，收集走过的边的出处和种子实体被提到的文档，
// 再按“离种子多远”“和问题的 BM25 分数”排序，取前 budget 篇。
func (ix *Index) LocalSearch(question string, hops, budget int) []string {
	seeds := ExtractEntities(question)
	dist := map[string]int{}
	docDist := map[string]int{}
	frontier := seeds
	for _, s := range seeds {
		dist[s] = 0
		for _, d := range ix.Graph.Mention[s] {
			setMin(docDist, d, 0)
		}
	}
	for h := 1; h <= hops; h++ {
		var next []string
		for _, n := range frontier {
			for _, nb := range ix.Graph.Neighbors(n) {
				for _, d := range ix.Graph.EdgeDocs(n, nb) {
					setMin(docDist, d, h-1)
				}
				if _, ok := dist[nb]; !ok {
					dist[nb] = h
					next = append(next, nb)
				}
			}
		}
		frontier = next
	}
	score := map[string]float64{}
	for _, h := range ix.BM25.Search(question, len(ix.Docs)) {
		score[h.ID] = h.Score
	}
	ids := make([]string, 0, len(docDist))
	for d := range docDist {
		ids = append(ids, d)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := ids[i], ids[j]
		if docDist[a] != docDist[b] {
			return docDist[a] < docDist[b]
		}
		if math.Abs(score[a]-score[b]) > 1e-9 {
			return score[a] > score[b]
		}
		return a < b
	})
	return ids[:min(budget, len(ids))]
}

func setMin(m map[string]int, k string, v int) {
	if old, ok := m[k]; !ok || v < old {
		m[k] = v
	}
}

// ---------- 评测 ----------

// SupportRecall = 找到的必需文档数 / 必需文档总数。
func SupportRecall(got []string, support []string) float64 {
	set := map[string]bool{}
	for _, g := range got {
		set[g] = true
	}
	n := 0
	for _, s := range support {
		if set[s] {
			n++
		}
	}
	return float64(n) / float64(len(support))
}

// ContainsAnswer 判断上下文里有没有出现答案实体。
func (ix *Index) ContainsAnswer(got []string, answer string) bool {
	for _, d := range got {
		if strings.Contains(ix.Docs[d], answer) {
			return true
		}
	}
	return false
}

// ThemeCoverage = 上下文里出现的主题数 / 主题总数（全局问题的指标）。
func (ix *Index) ThemeCoverage(got []string, themes []string) float64 {
	n := 0
	for _, th := range themes {
		for _, d := range got {
			if strings.Contains(ix.Docs[d], th) {
				n++
				break
			}
		}
	}
	return float64(n) / float64(len(themes))
}

func HitIDs(hs []Hit) []string {
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = h.ID
	}
	return out
}

func PointIDs(ps []Point) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Doc
	}
	return out
}
