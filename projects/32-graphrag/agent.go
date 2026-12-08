package graphrag

import "strings"

// SearchTool 是交给 Agent 的检索工具：输入查询和条数，返回结果。Agentic RAG 的核心就是把检索变成工具，
// 由 Agent 决定查不查、查什么、查几次，而不是在生成前固定检索一次。
type SearchTool func(query string, k int) []Hit

// Judge 判断现有上下文够不够回答问题。explored 是问题里的实体加上已经追查过的实体。
// 真实系统里是 LLM 的判断（或单独的评估模型）。
type Judge func(question string, context []string, explored map[string]bool) bool

// Step 记录 Agent 的一轮：发出的查询、新拿到的文档、下一步打算追查的实体。
type Step struct {
	Query   string
	NewDocs []string
	Follow  string
}

type Trace struct {
	Steps   []Step
	Context []string // 累计拿到的文档，按顺序、去重
	Stopped string   // 停止原因：enough / nothing_new / budget
}

// Agent 是一个确定性的多轮检索 Agent（用规则代替 LLM 的决策，方便测试）：
//  0. 第一轮先只查问题里提到的实体（问题分解：整句问题里“负责人是谁”这些词会把字面相近的文档顶上来）；
//  1. 用当前查询检索 K 条；
//  2. 新文档加入上下文；Judge 说够了就停；
//  3. 从新文档里找还没追查过、也不在问题里的实体，挑第一个，下一轮查这个实体（查询改写）；
//  4. 找不到新实体就停；最多 MaxCalls 轮。
//
// 第 3 步就是 LLM 在 Agentic RAG 里做的事：读完结果，决定下一步查什么。重复的查询不会再发。
type Agent struct {
	Search   SearchTool
	Judge    Judge
	Docs     map[string]string
	K        int
	MaxCalls int
	// Decompose 为 true 时第一轮只查问题里的实体。
	Decompose bool
	// Rewrite 决定追查下一个实体时的查询；nil 表示只查这个实体本身。
	Rewrite func(question, follow string) string
}

// AppendRewrite 把实体接在原问题后面当下一轮查询。看起来更“保险”，实际上原问题里的
// “负责人是谁”会持续把字面相近的文档顶上来，让检索偏离链条（练习里的 E5041 就是这样走偏的）。
func AppendRewrite(question, follow string) string { return question + " " + follow }

func (a Agent) Run(question string) Trace {
	var tr Trace
	have := map[string]bool{}
	explored := map[string]bool{}
	for _, e := range ExtractEntities(question) {
		explored[e] = true
	}
	asked := map[string]bool{}
	query := question
	if es := ExtractEntities(question); a.Decompose && len(es) > 0 {
		query = strings.Join(es, " ")
	}
	for len(tr.Steps) < a.MaxCalls {
		if asked[query] {
			tr.Stopped = "nothing_new"
			return tr
		}
		asked[query] = true
		step := Step{Query: query}
		for _, h := range a.Search(query, a.K) {
			if !have[h.ID] {
				have[h.ID] = true
				step.NewDocs = append(step.NewDocs, h.ID)
				tr.Context = append(tr.Context, h.ID)
			}
		}
		if a.Judge != nil && a.Judge(question, a.texts(tr.Context), explored) {
			tr.Steps = append(tr.Steps, step)
			tr.Stopped = "enough"
			return tr
		}
		for _, d := range step.NewDocs {
			for _, e := range entitiesInOrder(a.Docs[d]) {
				if !explored[e] {
					step.Follow = e
					break
				}
			}
			if step.Follow != "" {
				break
			}
		}
		tr.Steps = append(tr.Steps, step)
		if step.Follow == "" {
			tr.Stopped = "nothing_new"
			return tr
		}
		explored[step.Follow] = true
		if a.Rewrite != nil {
			query = a.Rewrite(question, step.Follow)
		} else {
			query = step.Follow
		}
	}
	tr.Stopped = "budget"
	return tr
}

func (a Agent) texts(ids []string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = a.Docs[id]
	}
	return out
}

// entitiesInOrder 按在文本中出现的先后返回实体。
func entitiesInOrder(text string) []string {
	es := ExtractEntities(text)
	pos := func(e string) int { return strings.Index(text, e) }
	for i := 1; i < len(es); i++ {
		for j := i; j > 0 && pos(es[j]) < pos(es[j-1]); j-- {
			es[j], es[j-1] = es[j-1], es[j]
		}
	}
	return es
}

// NaiveJudge 是一个太宽松的判断：上下文里出现任何人名，就认为找到了负责人。
// 它会被“字面相近但无关”的文档骗：比如“数据组负责人是陈默”和“E5041 报错了，负责人是谁”字面很像。
func NaiveJudge(question string, ctx []string, explored map[string]bool) bool {
	for _, t := range ctx {
		for e, typ := range Entities {
			if typ == "person" && strings.Contains(t, e) {
				return true
			}
		}
	}
	return false
}

// ChainJudge 要求证据连成链：某篇文档里同时出现人名和一个已经追查过的实体（问题里的或顺着链找到的）。
// 这是让 LLM 判断“这条证据和问题真的有关吗”的规则化版本。
func ChainJudge(question string, ctx []string, explored map[string]bool) bool {
	for _, t := range ctx {
		hasPerson, linked := false, false
		for _, e := range ExtractEntities(t) {
			if Entities[e] == "person" {
				hasPerson = true
			} else if explored[e] {
				linked = true
			}
		}
		if hasPerson && linked {
			return true
		}
	}
	return false
}
