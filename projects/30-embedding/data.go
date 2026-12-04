package embedding

import "math/rand"

// Clustered 生成 n 个带聚类结构的单位向量：先随机取 clusters 个中心，每个点 = 中心 + 噪声。
// 真实 embedding 也有这种“话题成簇”的结构，均匀随机向量反而不像真实数据。
// 用固定种子，测试可复现。
func Clustered(n, dim, clusters int, noise float64, seed int64) []Vec {
	r := rand.New(rand.NewSource(seed))
	centers := make([]Vec, clusters)
	for i := range centers {
		centers[i] = randomUnit(r, dim)
	}
	out := make([]Vec, n)
	for i := range out {
		c := centers[r.Intn(clusters)]
		v := make(Vec, dim)
		for j := range v {
			v[j] = c[j] + float32(r.NormFloat64()*noise)
		}
		out[i] = Normalize(v)
	}
	return out
}

func randomUnit(r *rand.Rand, dim int) Vec {
	v := make(Vec, dim)
	for j := range v {
		v[j] = float32(r.NormFloat64())
	}
	return Normalize(v)
}
