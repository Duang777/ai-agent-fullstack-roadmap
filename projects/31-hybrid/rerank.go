package hybrid

import "strings"

// Reranker 拿到查询和一批候选全文，重新打分。真实的重排模型（Cohere Rerank、Voyage rerank）是交叉编码器：
// 把查询和文档拼在一起送进一个模型，能看到两者之间的细节，比分别编码的向量准，但每个候选都要跑一次模型，
// 所以只能用在召回之后的几十到一两百个候选上。
type Reranker interface {
	Score(query, doc string) float64
}

// ToyCrossScorer 用规则模拟“同时看查询和文档”：
// 查询里的编号是否原样出现（精确匹配，向量做不到）＋ 概念重合（近义词，BM25 做不到）＋ 字面 bigram 覆盖率。
// 它只是为了让练习能离线跑，结论“重排能把前几名排对”要在真实模型上重新验证。
type ToyCrossScorer struct{ E *ConceptEmbedder }

func (r ToyCrossScorer) Score(query, doc string) float64 {
	low := strings.ToLower(doc)
	var s float64
	ids := Identifiers(query)
	for _, id := range ids {
		if strings.Contains(low, id) {
			s += 2.0 / float64(len(ids))
		}
	}
	s += dot(r.E.Embed(query), r.E.Embed(doc))
	qt := Tokenize(query)
	if len(qt) > 0 {
		dt := map[string]bool{}
		for _, t := range Tokenize(doc) {
			dt[t] = true
		}
		hit := 0
		for _, t := range qt {
			if dt[t] {
				hit++
			}
		}
		s += float64(hit) / float64(len(qt))
	}
	return s
}

// Rerank 对候选重新打分，取前 k 个。text 用 ID 取回候选全文。
func Rerank(r Reranker, query string, cands []Hit, text func(id string) string, k int) []Hit {
	out := make([]Hit, len(cands))
	for i, c := range cands {
		out[i] = Hit{c.ID, r.Score(query, text(c.ID))}
	}
	return top(out, k)
}
