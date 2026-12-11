package memory

import (
	"math"
	"sort"
)

// Event 是一条情景记忆：发生过的一件事（Agent 做过什么、结果如何、用户说过什么重要的话）。
type Event struct {
	ID         int
	At         float64 // 发生时间（小时）
	Text       string
	Importance int     // 1–10，Generative Agents 论文里由 LLM 打分
	LastAccess float64 // 上次被检索到的时间；新近度按它算
}

// Weights 是三项的权重。论文里三项都是 1。
type Weights struct{ Recency, Importance, Relevance float64 }

// Episodes 是情景记忆流。
type Episodes struct {
	Events []Event
	Decay  float64 // 每小时的衰减系数，论文用 0.995
}

func NewEpisodes() *Episodes { return &Episodes{Decay: 0.995} }

func (e *Episodes) Add(at float64, text string, importance int) {
	e.Events = append(e.Events, Event{ID: len(e.Events) + 1, At: at, Text: text, Importance: importance, LastAccess: at})
}

// Scored 是一次检索里每条记忆的三项分数（已归一化）和总分。
type Scored struct {
	Event
	Recency, Importance, Relevance, Total float64
}

// Retrieve 按 Generative Agents 的检索函数取前 k 条：
//
//	新近度 = decay ^ (现在 − 上次被检索的时间)，按小时
//	重要性 = 打分
//	相关性 = 和查询的相似度
//
// 三项分别在所有候选上做 min-max 归一化到 [0,1]，再加权求和。被取出的记忆会更新 LastAccess。
func (e *Episodes) Retrieve(query string, now float64, k int, w Weights) []Scored {
	n := len(e.Events)
	if n == 0 {
		return nil
	}
	rec, imp, rel := make([]float64, n), make([]float64, n), make([]float64, n)
	for i, ev := range e.Events {
		rec[i] = math.Pow(e.Decay, now-ev.LastAccess)
		imp[i] = float64(ev.Importance)
		rel[i] = Relevance(query, ev.Text)
	}
	minmax(rec)
	minmax(imp)
	minmax(rel)
	out := make([]Scored, n)
	for i, ev := range e.Events {
		out[i] = Scored{ev, rec[i], imp[i], rel[i], w.Recency*rec[i] + w.Importance*imp[i] + w.Relevance*rel[i]}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if math.Abs(out[i].Total-out[j].Total) > 1e-9 {
			return out[i].Total > out[j].Total
		}
		return out[i].ID > out[j].ID // 同分时新的在前
	})
	out = out[:min(k, n)]
	for _, s := range out {
		e.Events[s.ID-1].LastAccess = now
	}
	return out
}

func minmax(xs []float64) {
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, x := range xs {
		lo, hi = math.Min(lo, x), math.Max(hi, x)
	}
	for i := range xs {
		if hi-lo < 1e-12 {
			xs[i] = 0
		} else {
			xs[i] = (xs[i] - lo) / (hi - lo)
		}
	}
}

// Forget 删掉“又旧又不重要”的记忆：保留值 = 重要性/10 × 新近度，低于 threshold 的删除，
// 但重要性 >= keepAbove 的永远保留。返回删除的条数。
// Anthropic 文档的安全建议里也有一条：定期删除长期没被访问的记忆文件。
func (e *Episodes) Forget(now, threshold float64, keepAbove int) int {
	var kept []Event
	removed := 0
	for _, ev := range e.Events {
		v := float64(ev.Importance) / 10 * math.Pow(e.Decay, now-ev.LastAccess)
		if ev.Importance >= keepAbove || v >= threshold {
			kept = append(kept, ev)
		} else {
			removed++
		}
	}
	for i := range kept {
		kept[i].ID = i + 1
	}
	e.Events = kept
	return removed
}
