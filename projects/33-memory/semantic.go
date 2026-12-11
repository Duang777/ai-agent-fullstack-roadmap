package memory

import (
	"math"
	"regexp"
	"sort"
	"strings"
)

// ---------- 抽取：把一句话变成事实 ----------

// Fact 是一条语义记忆：某个主体的某个属性是什么值，从什么时候起成立，到什么时候失效。
type Fact struct {
	Subject, Attr, Value string
	From, To             float64 // 单位：小时。To=0 表示当前仍然成立
	Source               string  // 原话，留作出处
}

var factRules = []struct {
	re   *regexp.Regexp
	attr string // 为空时取第 1 个分组作属性名，第 2 个作值
}{
	{regexp.MustCompile(`我(?:现在)?住在([^，。,]+)`), "城市"},
	{regexp.MustCompile(`我搬到([^，。,了]+)`), "城市"},
	{regexp.MustCompile(`我(不吃[^，。,]+)`), "饮食"},
	{regexp.MustCompile(`我的([^，。,]{1,6}?)(?:改成了|换成了|改到了|是)([^，。,]+)`), ""},
}

// ExtractFacts 用规则代替 LLM 做事实抽取。真实系统里这一步是让模型读对话、输出结构化的事实
// （LangGraph 文档里的 profile / collection 两种写法，ChatGPT 的 save_memories 工具）。
func ExtractFacts(text string, at float64) []Fact {
	var out []Fact
	for _, r := range factRules {
		for _, m := range r.re.FindAllStringSubmatch(text, -1) {
			f := Fact{Subject: "用户", From: at, Source: text}
			if r.attr != "" {
				f.Attr, f.Value = r.attr, strings.TrimSpace(m[1])
			} else {
				f.Attr, f.Value = strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
			}
			out = append(out, f)
		}
	}
	return out
}

// ---------- 写法一：集合，只追加 ----------

// NoteStore 把每条记忆原话存成一条笔记，检索时按和问题的相似度排序。
// 这是最省事的写法（ChatGPT 早期的 save_memories 就是存字符串），问题在于新旧说法会同时留着。
type NoteStore struct{ Notes []Note }

type Note struct {
	Text string
	At   float64
}

func (s *NoteStore) Add(text string, at float64) { s.Notes = append(s.Notes, Note{text, at}) }

// Search 按相似度取前 k 条；同分时先写入的在前（和 ORDER BY score, id 一样）。
func (s *NoteStore) Search(q string, k int) []Note {
	type sc struct {
		n Note
		s float64
		i int
	}
	var all []sc
	for i, n := range s.Notes {
		if v := Relevance(q, n.Text); v > 0 {
			all = append(all, sc{n, v, i})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if math.Abs(all[i].s-all[j].s) > 1e-9 {
			return all[i].s > all[j].s
		}
		return all[i].i < all[j].i
	})
	var out []Note
	for _, a := range all[:min(k, len(all))] {
		out = append(out, a.n)
	}
	return out
}

// ---------- 写法二：按键更新，保留历史 ----------

// FactStore 以 (主体, 属性) 为键：新值到来时，把旧值的 To 设成现在（失效），再插入新值。
// 旧值不删除，所以既能回答“现在住哪”，也能回答“以前住哪”。这相当于 LangGraph 文档里的 profile 写法，
// 再加上一个有效期，数据库里常叫拉链表或双时态表。
type FactStore struct{ Facts []Fact }

func (s *FactStore) Upsert(f Fact) {
	for i := range s.Facts {
		old := &s.Facts[i]
		if old.Subject == f.Subject && old.Attr == f.Attr && old.To == 0 {
			if old.Value == f.Value {
				return // 重复，不写
			}
			old.To = f.From
		}
	}
	s.Facts = append(s.Facts, f)
}

// Current 返回当前有效的值。
func (s *FactStore) Current(subject, attr string) (Fact, bool) {
	for i := len(s.Facts) - 1; i >= 0; i-- {
		f := s.Facts[i]
		if f.Subject == subject && f.Attr == attr && f.To == 0 {
			return f, true
		}
	}
	return Fact{}, false
}

// AsOf 返回在时间 t 时有效的值（回答“那时候住哪”）。
func (s *FactStore) AsOf(subject, attr string, t float64) (Fact, bool) {
	for _, f := range s.Facts {
		if f.Subject == subject && f.Attr == attr && f.From <= t && (f.To == 0 || t < f.To) {
			return f, true
		}
	}
	return Fact{}, false
}

// AttrOf 把问题映射到属性（真实系统里由模型决定查哪个键，或者对键名做检索）。
func AttrOf(question string) string {
	for kw, attr := range map[string]string{"住": "城市", "城市": "城市", "截止": "截止日期", "吃": "饮食", "语言": "常用语言"} {
		if strings.Contains(question, kw) {
			return attr
		}
	}
	return ""
}

// ---------- 相似度 ----------

// Relevance 是练习用的相似度：两段文本 Tokenize 后的词集合的余弦相似度。
// 换成 5.1 课的向量 embedding，结论一样。
func Relevance(a, b string) float64 {
	sa, sb := set(Tokenize(a)), set(Tokenize(b))
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	n := 0
	for t := range sa {
		if sb[t] {
			n++
		}
	}
	return float64(n) / math.Sqrt(float64(len(sa)*len(sb)))
}

func set(ts []string) map[string]bool {
	m := map[string]bool{}
	for _, t := range ts {
		m[t] = true
	}
	return m
}

func contains(s, sub string) bool { return sub != "" && strings.Contains(s, sub) }
