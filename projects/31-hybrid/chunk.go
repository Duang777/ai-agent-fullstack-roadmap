package hybrid

import "strings"

// Chunk 是文档的一段。Start/End 是在原文中的 rune 偏移，用来回到原文、做引用高亮。
type Chunk struct {
	DocID      string
	Index      int
	Start, End int
	Text       string
	Headings   []string // 所在的标题路径，如 ["运维手册", "网关", "WebSocket"]
}

// FixedChunks 按固定长度切，相邻块重叠 overlap 个字符。最简单，但会把句子、表格从中间切断。
func FixedChunks(docID, text string, size, overlap int) []Chunk {
	if overlap >= size {
		panic("overlap must be smaller than size")
	}
	rs := []rune(text)
	var out []Chunk
	for start := 0; start < len(rs); start += size - overlap {
		end := min(start+size, len(rs))
		out = append(out, Chunk{DocID: docID, Index: len(out), Start: start, End: end, Text: string(rs[start:end])})
		if end == len(rs) {
			break
		}
	}
	return out
}

// DefaultSeparators 从粗到细：段落、换行、中英文句末标点、逗号，最后才按字符硬切。
var DefaultSeparators = []string{"\n\n", "\n", "。", ". ", "！", "？", "；", "，", ", "}

// RecursiveChunks 先按最粗的分隔符切，某一段还太长就用下一级分隔符再切，再把相邻的小段合并到不超过 size。
// 这样尽量在段落、句子边界断开。分隔符留在前一段末尾，所以拼起来就是原文。
func RecursiveChunks(docID, text string, size int, seps []string) []Chunk {
	pieces := splitRec(text, size, seps)
	var out []Chunk
	var cur strings.Builder
	start := 0
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		t := cur.String()
		out = append(out, Chunk{DocID: docID, Index: len(out), Start: start, End: start + len([]rune(t)), Text: t})
		start += len([]rune(t))
		cur.Reset()
	}
	for _, p := range pieces {
		if cur.Len() > 0 && len([]rune(cur.String()))+len([]rune(p)) > size {
			flush()
		}
		cur.WriteString(p)
	}
	flush()
	return out
}

func splitRec(text string, size int, seps []string) []string {
	if len([]rune(text)) <= size {
		return []string{text}
	}
	if len(seps) == 0 { // 没有分隔符可用了，按字符硬切
		var out []string
		rs := []rune(text)
		for i := 0; i < len(rs); i += size {
			out = append(out, string(rs[i:min(i+size, len(rs))]))
		}
		return out
	}
	parts := strings.SplitAfter(text, seps[0])
	var out []string
	for _, p := range parts {
		if p == "" {
			continue
		}
		out = append(out, splitRec(p, size, seps[1:])...)
	}
	return out
}

// MarkdownChunks 按标题把 Markdown 分节，每节再用 RecursiveChunks 切；每块记下所在的标题路径。
func MarkdownChunks(docID, title, md string, size int) []Chunk {
	type section struct {
		path []string
		body strings.Builder
		at   int
	}
	var secs []*section
	path := []string{title}
	cur := &section{path: append([]string(nil), path...)}
	offset := 0
	for _, line := range strings.SplitAfter(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if level := headingLevel(trimmed); level > 0 {
			if cur.body.Len() > 0 {
				secs = append(secs, cur)
			}
			// 一级标题对应 path[1]，以此类推
			depth := min(level, len(path))
			path = append(path[:depth], strings.TrimSpace(trimmed[level:]))
			cur = &section{path: append([]string(nil), path...), at: offset + len([]rune(line))}
		} else {
			if cur.body.Len() == 0 {
				cur.at = offset
			}
			cur.body.WriteString(line)
		}
		offset += len([]rune(line))
	}
	if cur.body.Len() > 0 {
		secs = append(secs, cur)
	}
	var out []Chunk
	for _, s := range secs {
		for _, c := range RecursiveChunks(docID, s.body.String(), size, DefaultSeparators) {
			c.Index = len(out)
			c.Start += s.at
			c.End += s.at
			c.Headings = s.path
			out = append(out, c)
		}
	}
	return out
}

func headingLevel(line string) int {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n == 0 || n >= len(line) || line[n] != ' ' {
		return 0
	}
	return n
}

// Contextualize 把标题路径拼到块前面再去建索引。这是 Anthropic “Contextual Retrieval” 的最便宜版本：
// 他们用模型为每块写 50–100 token 的上下文，这里只用现成的标题。
func (c Chunk) Contextualize() string {
	if len(c.Headings) == 0 {
		return c.Text
	}
	return strings.Join(c.Headings, " > ") + "\n" + c.Text
}
