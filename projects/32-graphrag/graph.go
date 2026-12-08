package graphrag

import (
	"regexp"
	"sort"
	"strings"
)

// Edge 是两个实体之间的关系。Weight 是它们在同一句里共同出现的次数，Docs 是出处（GraphRAG 里关系也带着来源文本单元）。
type Edge struct {
	A, B   string
	Weight float64
	Docs   []string
}

// Graph 是实体图：节点是实体，边是共现关系。
type Graph struct {
	Nodes   []string
	Edges   map[[2]string]*Edge
	adj     map[string]map[string]float64
	Mention map[string][]string // 实体 → 出现过它的文档
}

var sentenceEnd = regexp.MustCompile(`[。！？；]`)

// ExtractEntities 按实体表找出文本里出现的实体（按名字长短从长到短匹配，避免“推理服务”被拆成别的）。
// 真实的 GraphRAG 用 LLM 抽取，还会给每个实体、每条关系写一段描述；这里只做最小的确定性版本。
func ExtractEntities(text string) []string {
	names := make([]string, 0, len(Entities))
	for n := range Entities {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if len([]rune(names[i])) != len([]rune(names[j])) {
			return len([]rune(names[i])) > len([]rune(names[j]))
		}
		return names[i] < names[j]
	})
	seen := map[string]bool{}
	var out []string
	rest := text
	for _, n := range names {
		if strings.Contains(rest, n) {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
			rest = strings.ReplaceAll(rest, n, " ")
		}
	}
	sort.Strings(out)
	return out
}

// BuildGraph 对每篇文档的每一句，把句中出现的实体两两连边。
func BuildGraph(docs []Doc) *Graph {
	g := &Graph{Edges: map[[2]string]*Edge{}, adj: map[string]map[string]float64{}, Mention: map[string][]string{}}
	nodes := map[string]bool{}
	for _, d := range docs {
		for _, e := range ExtractEntities(d.Text) {
			g.Mention[e] = append(g.Mention[e], d.ID)
		}
		for _, s := range sentenceEnd.Split(d.Text, -1) {
			es := ExtractEntities(s)
			for _, e := range es {
				nodes[e] = true
			}
			for i := 0; i < len(es); i++ {
				for j := i + 1; j < len(es); j++ {
					k := [2]string{es[i], es[j]}
					ed := g.Edges[k]
					if ed == nil {
						ed = &Edge{A: es[i], B: es[j]}
						g.Edges[k] = ed
					}
					ed.Weight++
					if len(ed.Docs) == 0 || ed.Docs[len(ed.Docs)-1] != d.ID {
						ed.Docs = append(ed.Docs, d.ID)
					}
					g.link(es[i], es[j])
				}
			}
		}
	}
	for n := range nodes {
		g.Nodes = append(g.Nodes, n)
	}
	sort.Strings(g.Nodes)
	return g
}

func (g *Graph) link(a, b string) {
	if g.adj[a] == nil {
		g.adj[a] = map[string]float64{}
	}
	if g.adj[b] == nil {
		g.adj[b] = map[string]float64{}
	}
	g.adj[a][b]++
	g.adj[b][a]++
}

// Neighbors 返回邻居，按名字排序（保证结果确定）。
func (g *Graph) Neighbors(n string) []string {
	var out []string
	for m := range g.adj[n] {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

func (g *Graph) Degree(n string) float64 {
	var s float64
	for _, w := range g.adj[n] {
		s += w
	}
	return s
}

// EdgeDocs 返回两个实体之间那条边的出处。
func (g *Graph) EdgeDocs(a, b string) []string {
	if a > b {
		a, b = b, a
	}
	if e := g.Edges[[2]string{a, b}]; e != nil {
		return e.Docs
	}
	return nil
}
