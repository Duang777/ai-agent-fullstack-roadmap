package hybrid

// Query 是一条带标注的查询：Relevant 是人工标出的相关文档。Kind 用来分组看结果。
type Query struct {
	Text     string
	Relevant []string
	Kind     string // "id" 编号类、"para" 换说法、"mixed" 两者都有
}

// RecallAtK = 前 k 个结果里找到的相关文档数 / 相关文档总数。
func RecallAtK(got []Hit, relevant []string, k int) float64 {
	rel := map[string]bool{}
	for _, r := range relevant {
		rel[r] = true
	}
	n := 0
	for i, h := range got {
		if i >= k {
			break
		}
		if rel[h.ID] {
			n++
		}
	}
	return float64(n) / float64(len(relevant))
}

// ReciprocalRank = 1 / 第一个相关结果的名次；前 k 个里一个都没有时为 0。对所有查询取平均就是 MRR。
func ReciprocalRank(got []Hit, relevant []string, k int) float64 {
	rel := map[string]bool{}
	for _, r := range relevant {
		rel[r] = true
	}
	for i, h := range got {
		if i >= k {
			break
		}
		if rel[h.ID] {
			return 1 / float64(i+1)
		}
	}
	return 0
}

type Metrics struct {
	Recall, MRR float64
	N           int
}

// Evaluate 对一组查询跑 search，返回平均 Recall@k 和 MRR@k。kind 为空时统计全部。
func Evaluate(qs []Query, kind string, k int, search func(q string) []Hit) Metrics {
	var m Metrics
	for _, q := range qs {
		if kind != "" && q.Kind != kind {
			continue
		}
		got := search(q.Text)
		m.Recall += RecallAtK(got, q.Relevant, k)
		m.MRR += ReciprocalRank(got, q.Relevant, k)
		m.N++
	}
	if m.N > 0 {
		m.Recall /= float64(m.N)
		m.MRR /= float64(m.N)
	}
	return m
}
