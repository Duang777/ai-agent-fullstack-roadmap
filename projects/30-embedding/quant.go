package embedding

import (
	"math"
	"math/bits"
)

// Int8 量化：每个分量按全局最大绝对值缩放到 [-127, 127]。存储是 float32 的 1/4。
type Int8Index struct {
	scale float64
	codes [][]int8
}

func NewInt8Index(data []Vec) *Int8Index {
	var m float64
	for _, v := range data {
		for _, x := range v {
			m = math.Max(m, math.Abs(float64(x)))
		}
	}
	ix := &Int8Index{scale: m / 127}
	for _, v := range data {
		ix.codes = append(ix.codes, ix.encode(v))
	}
	return ix
}

func (ix *Int8Index) encode(v Vec) []int8 {
	c := make([]int8, len(v))
	for i, x := range v {
		q := math.Round(float64(x) / ix.scale)
		c[i] = int8(math.Max(-127, math.Min(127, q)))
	}
	return c
}

// TopK 用整数内积排序（适用于已归一化的向量，内积越大越相似）。
func (ix *Int8Index) TopK(q Vec, k int) []Hit {
	qc := ix.encode(q)
	h := make([]Hit, len(ix.codes))
	for id, c := range ix.codes {
		var s int64
		for i := range c {
			s += int64(c[i]) * int64(qc[i])
		}
		h[id] = Hit{id, -float64(s)}
	}
	sortHits(h)
	return firstN(h, k)
}

func (ix *Int8Index) Bytes() int { return len(ix.codes) * len(ix.codes[0]) }

// Binary 量化：每个分量只留符号位，一维 1 bit，存储是 float32 的 1/32。用汉明距离比较。
// 和 pgvector 的 binary_quantize 一样：大于 0 记 1，否则记 0。
type BinaryIndex struct{ codes [][]uint64 }

func BinaryQuantize(v Vec) []uint64 {
	out := make([]uint64, (len(v)+63)/64)
	for i, x := range v {
		if x > 0 {
			out[i/64] |= 1 << (i % 64)
		}
	}
	return out
}

func Hamming(a, b []uint64) int {
	n := 0
	for i := range a {
		n += bits.OnesCount64(a[i] ^ b[i])
	}
	return n
}

func NewBinaryIndex(data []Vec) *BinaryIndex {
	ix := &BinaryIndex{}
	for _, v := range data {
		ix.codes = append(ix.codes, BinaryQuantize(v))
	}
	return ix
}

func (ix *BinaryIndex) TopK(q Vec, k int) []Hit {
	qc := BinaryQuantize(q)
	h := make([]Hit, len(ix.codes))
	for id, c := range ix.codes {
		h[id] = Hit{id, float64(Hamming(c, qc))}
	}
	sortHits(h)
	return firstN(h, k)
}

func (ix *BinaryIndex) Bytes() int { return len(ix.codes) * len(ix.codes[0]) * 8 }

// Rerank 用原始向量对候选重新算距离，取前 k 个。“先粗排多取，再精排”是量化检索的标准做法。
func Rerank(data []Vec, q Vec, cands []Hit, k int, m Metric) []Hit {
	out := make([]Hit, len(cands))
	for i, c := range cands {
		out[i] = Hit{c.ID, m(data[c.ID], q)}
	}
	sortHits(out)
	return firstN(out, k)
}
