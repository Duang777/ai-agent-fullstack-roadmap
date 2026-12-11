package memory

import (
	"strings"
	"unicode/utf8"
)

// Msg 是上下文里的一条消息。
type Msg struct {
	Role, Text string
	At         float64
}

// Context 模拟 MemGPT 的主上下文：固定的系统指令之外，是一个 FIFO 消息队列，队首放一段递归摘要。
// 论文的做法：
//   - 提示词 token 超过“警告线”（例如窗口的 70%）时，往队列里插一条系统消息，提醒模型
//     把重要信息存到工作上下文或归档存储（内存压力提醒）；
//   - 超过“清空线”（例如 100%）时，驱逐一批旧消息（例如窗口的 50%），
//     用旧摘要加被驱逐的消息生成新的递归摘要。被驱逐的消息仍保存在回忆存储（recall storage）里，可以再查。
//
// 这里用字符数代替 token 数。
type Context struct {
	Window     int
	WarnAt     float64 // 0.7
	EvictFrac  float64 // 0.5
	SummaryCap int     // 摘要最多保留的字符数；0 表示不做摘要
	Summary    string
	Queue      []Msg
	Recall     []Msg // 被驱逐的原文，完整保存
	// OnPressure 在越过警告线时调用，参数是当前队列。Agent 在这里把要紧的事写进长期记忆。
	OnPressure func(queue []Msg)

	Warnings, Flushes int
	warned            bool
}

func NewContext(window, summaryCap int) *Context {
	return &Context{Window: window, WarnAt: 0.7, EvictFrac: 0.5, SummaryCap: summaryCap}
}

func (c *Context) Size() int {
	n := utf8.RuneCountInString(c.Summary)
	for _, m := range c.Queue {
		n += utf8.RuneCountInString(m.Text)
	}
	return n
}

func (c *Context) Add(m Msg) {
	c.Queue = append(c.Queue, m)
	if !c.warned && float64(c.Size()) > c.WarnAt*float64(c.Window) {
		c.warned = true
		c.Warnings++
		if c.OnPressure != nil {
			c.OnPressure(append([]Msg(nil), c.Queue...))
		}
	}
	if c.Size() > c.Window {
		c.flush()
	}
}

func (c *Context) flush() {
	c.Flushes++
	target := int(c.EvictFrac * float64(c.Window))
	freed := 0
	var evicted []Msg
	for len(c.Queue) > 1 && freed < target {
		freed += utf8.RuneCountInString(c.Queue[0].Text)
		evicted = append(evicted, c.Queue[0])
		c.Queue = c.Queue[1:]
	}
	c.Recall = append(c.Recall, evicted...)
	c.Summary = c.summarize(c.Summary, evicted)
	c.warned = false
}

// summarize 是递归摘要的玩具版：旧摘要 + 每条被驱逐消息的第一个分句，超过容量时从最旧的一端截掉。
// 真实的递归摘要由 LLM 生成；容量有限这一点是一样的：摘要一次次重写，越早的细节越容易丢。
func (c *Context) summarize(old string, evicted []Msg) string {
	if c.SummaryCap == 0 {
		return ""
	}
	parts := []string{}
	if old != "" {
		parts = append(parts, old)
	}
	for _, m := range evicted {
		if m.Role != "user" {
			continue
		}
		first := m.Text
		if i := strings.IndexAny(first, "，。"); i > 0 {
			first = first[:i]
		}
		parts = append(parts, first)
	}
	s := []rune(strings.Join(parts, "；"))
	if len(s) > c.SummaryCap {
		s = s[len(s)-c.SummaryCap:]
	}
	return string(s)
}

// Text 是当前上下文里模型能看到的全部文字。
func (c *Context) Text() string {
	var b strings.Builder
	b.WriteString(c.Summary)
	for _, m := range c.Queue {
		b.WriteString("\n" + m.Text)
	}
	return b.String()
}
