package hybrid

import (
	"math"
	"sort"
	"strings"
)

// ConceptEmbedder 是一个玩具“语义模型”：用同义词表把文字映射到概念，向量的每一维是一个概念。
// 它模拟真实 embedding 的两个特点：
//   - 懂近义词：“太慢”“卡住”“超时”都落在同一维，字面不同也能匹配；
//   - 不认识编号：E5041、x509 这种词不在词表里，对向量毫无贡献。
//
// 真实模型远比这强，但这两点在真实模型上同样成立（Anthropic Contextual Retrieval 一文举的例子就是错误码 TS-999）。
type ConceptEmbedder struct {
	concepts []string
	terms    []struct {
		term    string
		concept int
	}
}

func NewConceptEmbedder(lexicon map[string][]string) *ConceptEmbedder {
	e := &ConceptEmbedder{}
	names := make([]string, 0, len(lexicon))
	for c := range lexicon {
		names = append(names, c)
	}
	sort.Strings(names)
	for i, c := range names {
		e.concepts = append(e.concepts, c)
		for _, t := range lexicon[c] {
			e.terms = append(e.terms, struct {
				term    string
				concept int
			}{strings.ToLower(t), i})
		}
	}
	return e
}

func (e *ConceptEmbedder) Dim() int { return len(e.concepts) }

// Embed 返回单位向量；文本里一个概念词都没有时返回零向量。
func (e *ConceptEmbedder) Embed(text string) []float32 {
	low := strings.ToLower(text)
	v := make([]float32, len(e.concepts))
	for _, t := range e.terms {
		v[t.concept] += float32(strings.Count(low, t.term))
	}
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	if n == 0 {
		return v
	}
	n = math.Sqrt(n)
	for i := range v {
		v[i] = float32(float64(v[i]) / n)
	}
	return v
}

func dot(a, b []float32) float64 {
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

// DenseIndex 是精确的向量检索（5.1 课讲过的暴力扫描），分数是余弦相似度。
type DenseIndex struct {
	E    *ConceptEmbedder
	ids  []string
	vecs [][]float32
}

func (ix *DenseIndex) Add(id, text string) {
	ix.ids = append(ix.ids, id)
	ix.vecs = append(ix.vecs, ix.E.Embed(text))
}

func (ix *DenseIndex) Vector(i int) []float32 { return ix.vecs[i] }

// Search 返回相似度大于 0 的前 k 个。查询向量是零向量（一个概念词都没有）时返回空。
func (ix *DenseIndex) Search(query string, k int) []Hit {
	q := ix.E.Embed(query)
	var hs []Hit
	for i, v := range ix.vecs {
		if s := dot(q, v); s > 0 {
			hs = append(hs, Hit{ix.ids[i], s})
		}
	}
	return top(hs, k)
}
