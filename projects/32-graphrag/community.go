package graphrag

import "sort"

// Louvain 做层次社区发现，返回每一层的划分（levels[0] 最细，最后一层最粗）。
// 每一层分两步：
//  1. 局部移动：每个节点先自成一个社区，反复把节点移到让模块度增加最多的邻居社区，直到没有节点再移动；
//  2. 聚合：把每个社区缩成一个超级节点（社区内部的边变成自环），在新图上重复第 1 步。
//
// 直到某一层没有任何合并为止。GraphRAG 用的是 Leiden 算法（Louvain 的改进版，保证社区内部连通），
// 同样产出层次结构：低层社区小而具体，高层社区大而概括。
func Louvain(g *Graph) []map[string]int {
	// 把实体图转成整数下标的加权图
	idx := map[string]int{}
	for i, n := range g.Nodes {
		idx[n] = i
	}
	w := make([]map[int]float64, len(g.Nodes))
	for i := range w {
		w[i] = map[int]float64{}
	}
	for _, e := range g.Edges {
		a, b := idx[e.A], idx[e.B]
		w[a][b] += e.Weight
		w[b][a] += e.Weight
	}
	member := make([]int, len(g.Nodes)) // 原始节点 → 当前超级节点
	for i := range member {
		member[i] = i
	}
	var levels []map[string]int
	for {
		comm := localMove(w)
		k := 0
		for _, c := range comm {
			k = max(k, c+1)
		}
		if k == len(w) { // 没有任何合并
			break
		}
		for i := range member {
			member[i] = comm[member[i]]
		}
		level := map[string]int{}
		for i, n := range g.Nodes {
			level[n] = member[i]
		}
		levels = append(levels, renumber(g.Nodes, level))
		// 聚合成超级节点
		nw := make([]map[int]float64, k)
		for i := range nw {
			nw[i] = map[int]float64{}
		}
		for a := range w {
			for b, x := range w[a] {
				nw[comm[a]][comm[b]] += x
			}
		}
		w = nw
	}
	return levels
}

// localMove 是 Louvain 的第一步，返回每个节点所属社区（0..k-1）。
// 增益公式：把节点 i 放进社区 C，模块度的变化正比于 k_i,in − Σ_tot·k_i / 2m。
func localMove(w []map[int]float64) []int {
	n := len(w)
	deg := make([]float64, n)
	var m2 float64
	for i := range w {
		for _, x := range w[i] {
			deg[i] += x
		}
		m2 += deg[i]
	}
	comm := make([]int, n)
	tot := make([]float64, n)
	for i := range comm {
		comm[i] = i
		tot[i] = deg[i]
	}
	for moved := true; moved; {
		moved = false
		for i := 0; i < n; i++ { // 固定顺序，结果确定
			old := comm[i]
			tot[old] -= deg[i]
			links := map[int]float64{}
			for j, x := range w[i] {
				if j != i {
					links[comm[j]] += x
				}
			}
			best, bestGain := old, links[old]-tot[old]*deg[i]/m2
			cands := make([]int, 0, len(links))
			for c := range links {
				cands = append(cands, c)
			}
			sort.Ints(cands)
			for _, c := range cands {
				if gain := links[c] - tot[c]*deg[i]/m2; gain > bestGain+1e-12 {
					best, bestGain = c, gain
				}
			}
			comm[i] = best
			tot[best] += deg[i]
			if best != old {
				moved = true
			}
		}
	}
	// 压缩编号
	re := map[int]int{}
	for i := range comm {
		if _, ok := re[comm[i]]; !ok {
			re[comm[i]] = len(re)
		}
		comm[i] = re[comm[i]]
	}
	return comm
}

// renumber 把社区编号改成 0..k-1，按社区里最小的节点名排序，便于测试和阅读。
func renumber(nodes []string, comm map[string]int) map[string]int {
	first := map[int]string{}
	for _, n := range nodes {
		if f, ok := first[comm[n]]; !ok || n < f {
			first[comm[n]] = n
		}
	}
	ids := make([]int, 0, len(first))
	for c := range first {
		ids = append(ids, c)
	}
	sort.Slice(ids, func(i, j int) bool { return first[ids[i]] < first[ids[j]] })
	re := map[int]int{}
	for i, c := range ids {
		re[c] = i
	}
	out := map[string]int{}
	for n, c := range comm {
		out[n] = re[c]
	}
	return out
}

// Modularity 计算一个划分的模块度 Q = Σ_c [ L_c/m − (D_c/2m)² ]：
// L_c 是社区内部的边权，D_c 是社区内节点度之和，m 是总边权。Q 越大，社区内部连得越紧、社区之间连得越少。
func Modularity(g *Graph, comm map[string]int) float64 {
	var m float64
	for _, e := range g.Edges {
		m += e.Weight
	}
	in := map[int]float64{}
	deg := map[int]float64{}
	for _, e := range g.Edges {
		if comm[e.A] == comm[e.B] {
			in[comm[e.A]] += e.Weight
		}
	}
	for _, n := range g.Nodes {
		deg[comm[n]] += g.Degree(n)
	}
	var q float64
	for c, d := range deg {
		q += in[c]/m - (d/(2*m))*(d/(2*m))
	}
	return q
}

// Members 返回每个社区的成员（已排序）。
func Members(comm map[string]int) [][]string {
	k := 0
	for _, c := range comm {
		k = max(k, c+1)
	}
	out := make([][]string, k)
	for n, c := range comm {
		out[c] = append(out[c], n)
	}
	for _, m := range out {
		sort.Strings(m)
	}
	return out
}
