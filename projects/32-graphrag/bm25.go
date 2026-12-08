package graphrag

import (
	"math"
	"sort"
)

type Hit struct {
	ID    string
	Score float64 // 越大越相关
}

func sortHits(hs []Hit) {
	sort.SliceStable(hs, func(i, j int) bool {
		if hs[i].Score != hs[j].Score {
			return hs[i].Score > hs[j].Score
		}
		return hs[i].ID < hs[j].ID
	})
}

func top(hs []Hit, k int) []Hit {
	sortHits(hs)
	if len(hs) > k {
		return hs[:k]
	}
	return hs
}

// BM25 是 Okapi BM25：
//
//	score(D,Q) = Σ IDF(q) · tf·(k1+1) / (tf + k1·(1 − b + b·|D|/avgdl))
//	IDF(q)     = ln((N − n + 0.5)/(n + 0.5) + 1)
//
// 三个要点：稀有词权重高（IDF），同一个词出现多次收益递减（k1 饱和），长文档被惩罚（b）。
type BM25 struct {
	K1, B float64
	ids   []string
	tf    []map[string]int
	lens  []int
	df    map[string]int
	total int
}

func NewBM25() *BM25 { return &BM25{K1: 1.2, B: 0.75, df: map[string]int{}} }

func (ix *BM25) Add(id, text string) {
	toks := Tokenize(text)
	tf := map[string]int{}
	for _, t := range toks {
		tf[t]++
	}
	for t := range tf {
		ix.df[t]++
	}
	ix.ids = append(ix.ids, id)
	ix.tf = append(ix.tf, tf)
	ix.lens = append(ix.lens, len(toks))
	ix.total += len(toks)
}

func (ix *BM25) IDF(term string) float64 {
	n, N := float64(ix.df[term]), float64(len(ix.ids))
	return math.Log((N-n+0.5)/(n+0.5) + 1)
}

// Search 只返回至少命中一个词的文档：没有任何词重合时 BM25 是 0，不该出现在结果里。
func (ix *BM25) Search(query string, k int) []Hit {
	avg := float64(ix.total) / float64(len(ix.ids))
	qs := map[string]bool{}
	for _, t := range Tokenize(query) {
		qs[t] = true
	}
	var hs []Hit
	for i, tf := range ix.tf {
		var s float64
		for q := range qs {
			f := float64(tf[q])
			if f == 0 {
				continue
			}
			s += ix.IDF(q) * f * (ix.K1 + 1) / (f + ix.K1*(1-ix.B+ix.B*float64(ix.lens[i])/avg))
		}
		if s > 0 {
			hs = append(hs, Hit{ix.ids[i], s})
		}
	}
	return top(hs, k)
}
