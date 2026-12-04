package embedding

import (
	"container/heap"
	"sort"
)

type Hit struct {
	ID   int
	Dist float64
}

// maxHeap 保留当前最好的 k 个，堆顶是其中最差的。
type maxHeap []Hit

func (h maxHeap) Len() int           { return len(h) }
func (h maxHeap) Less(i, j int) bool { return h[i].Dist > h[j].Dist }
func (h maxHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *maxHeap) Push(x any)        { *h = append(*h, x.(Hit)) }
func (h *maxHeap) Pop() any          { o := *h; x := o[len(o)-1]; *h = o[:len(o)-1]; return x }
func (h maxHeap) top() Hit           { return h[0] }
func sortHits(hs []Hit)              { sort.Slice(hs, func(i, j int) bool { return less(hs[i], hs[j]) }) }
func less(a, b Hit) bool             { return a.Dist < b.Dist || (a.Dist == b.Dist && a.ID < b.ID) }

// ExactTopK 是暴力扫描：和每个向量算一次距离，用大小为 k 的堆留下最近的 k 个。
// 这就是 pgvector 没有索引时做的事，召回率永远是 1。
func ExactTopK(data []Vec, q Vec, k int, m Metric, keep func(id int) bool) []Hit {
	h := &maxHeap{}
	for id, v := range data {
		if keep != nil && !keep(id) {
			continue
		}
		d := m(v, q)
		if h.Len() < k {
			heap.Push(h, Hit{id, d})
		} else if d < h.top().Dist {
			(*h)[0] = Hit{id, d}
			heap.Fix(h, 0)
		}
	}
	out := append([]Hit(nil), (*h)...)
	sortHits(out)
	return out
}

// Recall 计算 got 里有多少落在 truth 中（Recall@k = |got ∩ truth| / |truth|）。
func Recall(got, truth []Hit) float64 {
	if len(truth) == 0 {
		return 1
	}
	in := map[int]bool{}
	for _, h := range truth {
		in[h.ID] = true
	}
	n := 0
	for _, h := range got {
		if in[h.ID] {
			n++
		}
	}
	return float64(n) / float64(len(truth))
}

func IDs(hs []Hit) []int {
	out := make([]int, len(hs))
	for i, h := range hs {
		out[i] = h.ID
	}
	return out
}
