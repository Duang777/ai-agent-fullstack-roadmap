// Package memory 实现 Agent 的几种记忆：Anthropic memory 工具的服务端处理、语义记忆（事实的写入与更新）、情景记忆（按新近度、重要性、相关性检索）、MemGPT 式的上下文队列（内存压力提醒、驱逐与递归摘要）。
package memory

import (
	"strings"
	"unicode"
)

// Tokenize 是 BM25 用的分词：
//   - ASCII 的字母、数字以及中间的 _ . - 连成一个词（E5041、proxy.read_timeout、ts-999 都保持完整），统一小写；
//   - 连续的汉字切成相邻两字的 bigram（“网关超时” → 网关、关超、超时）；只有一个汉字时保留单字；
//   - 其它字符都是分隔符。
//
// 中文不切词就没法做 BM25，而真正的中文分词（jieba 等）需要词典；bigram 不要词典，召回高、精度低，是最常见的折中。
func Tokenize(s string) []string {
	var out []string
	rs := []rune(strings.ToLower(s))
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case isWord(r):
			j := i
			for j < len(rs) && (isWord(rs[j]) || (isJoin(rs[j]) && j+1 < len(rs) && isWord(rs[j+1]))) {
				j++
			}
			out = append(out, string(rs[i:j]))
			i = j
		case unicode.Is(unicode.Han, r):
			j := i
			for j < len(rs) && unicode.Is(unicode.Han, rs[j]) {
				j++
			}
			if j-i == 1 {
				out = append(out, string(rs[i]))
			}
			for k := i; k+1 < j; k++ {
				out = append(out, string(rs[k:k+2]))
			}
			i = j
		default:
			i++
		}
	}
	return out
}

func isWord(r rune) bool { return r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
func isJoin(r rune) bool { return r == '_' || r == '.' || r == '-' }

// Identifiers 返回查询里“像编号”的词：含数字，或者含 _ . -。这类词 embedding 模型最容易错过。
func Identifiers(s string) []string {
	var out []string
	for _, t := range Tokenize(s) {
		if t[0] < 128 && strings.ContainsAny(t, "0123456789_.-") {
			out = append(out, t)
		}
	}
	return out
}

// Bigramize 把文本转成空格分隔的词，交给 Postgres 的 'simple' 配置建 tsvector（见 pg.go）。
func Bigramize(s string) string { return strings.Join(Tokenize(s), " ") }
