package hybrid

// RRF（Reciprocal Rank Fusion，Cormack 等 2009）：每个文档的分数 = Σ w / (k + rank)，rank 从 1 开始。
// 只用名次、不用原始分数，所以 BM25（无上界）和余弦（-1 到 1）可以直接合并。
// k 越大，各名次之间的差距越小；论文和很多实现用 60，Qdrant 默认是 2（它的 rank 从 0 开始）。
func RRF(lists [][]Hit, k float64, weights []float64, limit int) []Hit {
	score := map[string]float64{}
	for li, l := range lists {
		w := 1.0
		if weights != nil {
			w = weights[li]
		}
		for rank, h := range l {
			score[h.ID] += w / (k + float64(rank+1))
		}
	}
	return fromMap(score, limit)
}

// LinearRaw 直接把两路原始分数按 alpha 加权相加。BM25 分数可以是 10 以上，余弦不超过 1，
// 所以几乎只剩 BM25 在起作用。这是混合检索最常见的错误写法。
func LinearRaw(a, b []Hit, alpha float64, limit int) []Hit {
	score := map[string]float64{}
	for _, h := range a {
		score[h.ID] += alpha * h.Score
	}
	for _, h := range b {
		score[h.ID] += (1 - alpha) * h.Score
	}
	return fromMap(score, limit)
}

// LinearMinMax 先把每一路分数按本次结果的最小、最大值缩放到 [0,1]，再加权。
func LinearMinMax(a, b []Hit, alpha float64, limit int) []Hit {
	return LinearRaw(minmax(a), minmax(b), alpha, limit)
}

func minmax(hs []Hit) []Hit {
	if len(hs) == 0 {
		return nil
	}
	lo, hi := hs[0].Score, hs[0].Score
	for _, h := range hs {
		lo, hi = min(lo, h.Score), max(hi, h.Score)
	}
	out := make([]Hit, len(hs))
	for i, h := range hs {
		s := 1.0
		if hi > lo {
			s = (h.Score - lo) / (hi - lo)
		}
		out[i] = Hit{h.ID, s}
	}
	return out
}

func fromMap(m map[string]float64, limit int) []Hit {
	hs := make([]Hit, 0, len(m))
	for id, s := range m {
		hs = append(hs, Hit{id, s})
	}
	return top(hs, limit)
}
