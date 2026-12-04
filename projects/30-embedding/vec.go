// Package embedding 用纯 Go 实现向量检索的核心：距离、精确 top-k、HNSW、量化，
// 再用 Postgres + pgvector 对照验证同样的现象。
package embedding

import "math"

type Vec []float32

func Dot(a, b Vec) float64 {
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func Norm(a Vec) float64 { return math.Sqrt(Dot(a, a)) }

// L2 是欧氏距离。
func L2(a, b Vec) float64 {
	var s float64
	for i := range a {
		d := float64(a[i]) - float64(b[i])
		s += d * d
	}
	return math.Sqrt(s)
}

// CosineDistance = 1 - 余弦相似度，和 pgvector 的 <=> 一致。零向量没有方向，返回 NaN。
func CosineDistance(a, b Vec) float64 {
	na, nb := Norm(a), Norm(b)
	if na == 0 || nb == 0 {
		return math.NaN()
	}
	return 1 - Dot(a, b)/(na*nb)
}

// Normalize 返回长度为 1 的新向量。
func Normalize(a Vec) Vec {
	n := Norm(a)
	out := make(Vec, len(a))
	if n == 0 {
		return out
	}
	for i, x := range a {
		out[i] = float32(float64(x) / n)
	}
	return out
}

// Truncate 取前 d 维（Matryoshka 截断）。截断后长度不再是 1，renormalize 为 true 时重新归一化。
func Truncate(a Vec, d int, renormalize bool) Vec {
	out := append(Vec(nil), a[:d]...)
	if renormalize {
		return Normalize(out)
	}
	return out
}

// Metric 是距离函数：越小越相似。
type Metric func(a, b Vec) float64

var (
	MetricL2     Metric = L2
	MetricCosine Metric = CosineDistance
	// MetricNegDot 对应 pgvector 的 <#>：返回负内积，这样“越小越相似”对三种距离都成立。
	MetricNegDot Metric = func(a, b Vec) float64 { return -Dot(a, b) }
)
