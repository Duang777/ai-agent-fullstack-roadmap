package embedding

import (
	"container/heap"
	"math"
	"math/rand"
)

// HNSW 是 Malkov & Yashunin（arXiv 1603.09320）分层可导航小世界图的简化实现：
// 每个点随机分到若干层，层越高点越少；搜索从最高层贪心下降，到第 0 层做一次宽度为 ef 的最佳优先搜索。
// 参数名和 pgvector 一致：M（m）、EfConstruction（ef_construction）、EfSearch（hnsw.ef_search）。
type HNSW struct {
	M, EfConstruction, EfSearch int
	Metric                      Metric

	data   []Vec
	levels []int
	links  [][][]int // links[id][layer] = 邻居
	entry  int
	maxLvl int
	rng    *rand.Rand
	mL     float64
}

func NewHNSW(m, efConstruction int, metric Metric, seed int64) *HNSW {
	return &HNSW{M: m, EfConstruction: efConstruction, EfSearch: 40, Metric: metric,
		entry: -1, rng: rand.New(rand.NewSource(seed)), mL: 1 / math.Log(float64(m))}
}

func (h *HNSW) Len() int { return len(h.data) }

func (h *HNSW) maxConn(layer int) int {
	if layer == 0 {
		return 2 * h.M // 第 0 层连接数翻倍，和论文、pgvector 一致
	}
	return h.M
}

func (h *HNSW) Add(v Vec) int {
	id := len(h.data)
	lvl := int(math.Floor(-math.Log(1-h.rng.Float64()) * h.mL))
	h.data = append(h.data, v)
	h.levels = append(h.levels, lvl)
	h.links = append(h.links, make([][]int, lvl+1))
	if h.entry < 0 {
		h.entry, h.maxLvl = id, lvl
		return id
	}
	ep := h.entry
	for l := h.maxLvl; l > lvl; l-- { // 高层：贪心找最近点
		ep = h.searchLayer(v, []int{ep}, 1, l, nil)[0].ID
	}
	eps := []int{ep}
	for l := min(lvl, h.maxLvl); l >= 0; l-- {
		cands := h.searchLayer(v, eps, h.EfConstruction, l, nil)
		neigh := firstN(cands, h.M)
		h.links[id][l] = IDs(neigh)
		for _, n := range neigh { // 双向连接，超出上限就只留最近的
			h.links[n.ID][l] = append(h.links[n.ID][l], id)
			if len(h.links[n.ID][l]) > h.maxConn(l) {
				h.links[n.ID][l] = h.prune(n.ID, h.links[n.ID][l], h.maxConn(l))
			}
		}
		eps = IDs(cands)
	}
	if lvl > h.maxLvl {
		h.entry, h.maxLvl = id, lvl
	}
	return id
}

func (h *HNSW) prune(id int, ns []int, keep int) []int {
	hs := make([]Hit, len(ns))
	for i, n := range ns {
		hs[i] = Hit{n, h.Metric(h.data[id], h.data[n])}
	}
	sortHits(hs)
	return IDs(hs[:keep])
}

func firstN(hs []Hit, n int) []Hit {
	if len(hs) > n {
		return hs[:n]
	}
	return hs
}

type minHeap []Hit

func (h minHeap) Len() int           { return len(h) }
func (h minHeap) Less(i, j int) bool { return h[i].Dist < h[j].Dist }
func (h minHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *minHeap) Push(x any)        { *h = append(*h, x.(Hit)) }
func (h *minHeap) Pop() any          { o := *h; x := o[len(o)-1]; *h = o[:len(o)-1]; return x }

// searchLayer 是最佳优先搜索：candidates 按距离从近到远展开，results 只保留最近的 ef 个。
// keep 不为 nil 时，只有 keep 为真的点能进入结果，但所有点都会被展开（图仍然连通）。
func (h *HNSW) searchLayer(q Vec, eps []int, ef, layer int, visits *int) []Hit {
	visited := map[int]bool{}
	cand := &minHeap{}
	res := &maxHeap{}
	for _, e := range eps {
		d := h.Metric(h.data[e], q)
		visited[e] = true
		heap.Push(cand, Hit{e, d})
		heap.Push(res, Hit{e, d})
	}
	for res.Len() > ef {
		heap.Pop(res)
	}
	for cand.Len() > 0 {
		c := heap.Pop(cand).(Hit)
		if res.Len() >= ef && c.Dist > res.top().Dist {
			break
		}
		for _, n := range h.links[c.ID][layer] {
			if visited[n] {
				continue
			}
			visited[n] = true
			if visits != nil {
				*visits++
			}
			d := h.Metric(h.data[n], q)
			if res.Len() < ef || d < res.top().Dist {
				heap.Push(cand, Hit{n, d})
				heap.Push(res, Hit{n, d})
				if res.Len() > ef {
					heap.Pop(res)
				}
			}
		}
	}
	out := append([]Hit(nil), (*res)...)
	sortHits(out)
	return out
}

// Search 返回最近的 k 个和这次搜索算了多少次距离。ef = max(EfSearch, k)。
func (h *HNSW) Search(q Vec, k int) ([]Hit, int) {
	if h.entry < 0 {
		return nil, 0
	}
	visits := 0
	ep := h.entry
	for l := h.maxLvl; l > 0; l-- {
		ep = h.searchLayer(q, []int{ep}, 1, l, &visits)[0].ID
	}
	res := h.searchLayer(q, []int{ep}, max(h.EfSearch, k), 0, &visits)
	return firstN(res, k), visits
}

// SearchPostFilter 模拟 pgvector 的默认行为：先用索引取 ef 个候选，再按条件过滤，最后取 k 个。
// 条件只命中 10% 的行、ef=40 时，平均只剩 4 个。
func (h *HNSW) SearchPostFilter(q Vec, k int, keep func(int) bool) []Hit {
	ef := max(h.EfSearch, k)
	cands, _ := h.Search(q, ef)
	var out []Hit
	for _, c := range cands {
		if keep(c.ID) {
			out = append(out, c)
		}
	}
	return firstN(out, k)
}

// SearchIterative 模拟 pgvector 0.8 的 iterative scan：结果不够就把 ef 加倍再搜，直到够了或者访问上限。
func (h *HNSW) SearchIterative(q Vec, k int, keep func(int) bool, maxEf int) []Hit {
	ef := max(h.EfSearch, k)
	for {
		cands, _ := h.Search(q, ef)
		var out []Hit
		for _, c := range cands {
			if keep(c.ID) {
				out = append(out, c)
			}
		}
		if len(out) >= k || ef >= maxEf || ef >= h.Len() {
			return firstN(out, k)
		}
		ef *= 2
	}
}
