package memory

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// MemTool 是 Anthropic memory 工具（memory_20250818）的客户端处理器：模型只“请求”文件操作，
// 真正执行的是你的程序。这里用内存里的 map 当存储，键是 /memories 下的文件路径；
// 换成数据库或按用户分目录，只需替换 files。
//
// 返回字符串照官方文档的推荐写法：模型读的是这些文字，所以格式要稳定。
type MemTool struct {
	mu    sync.Mutex
	files map[string]string
	// MaxFileChars 限制单个文件大小（文档的安全建议：跟踪并限制文件大小）。0 表示不限。
	MaxFileChars int
	// Redact 在写入前清洗内容（文档建议：写入前去掉敏感信息）。nil 表示不处理。
	Redact func(string) string
}

const memRoot = "/memories"

func NewMemTool() *MemTool { return &MemTool{files: map[string]string{}} }

// Command 是模型发来的 input。
type Command struct {
	Command    string `json:"command"`
	Path       string `json:"path"`
	ViewRange  []int  `json:"view_range"`
	FileText   string `json:"file_text"`
	OldStr     string `json:"old_str"`
	NewStr     string `json:"new_str"`
	InsertLine int    `json:"insert_line"`
	InsertText string `json:"insert_text"`
	OldPath    string `json:"old_path"`
	NewPath    string `json:"new_path"`
}

// Result 对应 tool_result：IsError 为 true 时，回给模型的 tool_result 要设置 is_error。
type Result struct {
	Content string
	IsError bool
}

func errf(format string, a ...any) Result { return Result{fmt.Sprintf(format, a...), true} }

// SafePath 校验并规范化路径，防止目录穿越（文档的警告：/memories/../../secrets.env 这类路径必须拒绝）：
//   - 先做 URL 解码（%2e%2e%2f 就是 ../）；
//   - 拒绝反斜杠和任何 .. 段；
//   - path.Clean 之后必须仍是 /memories 或在它下面。
func SafePath(p string) (string, error) {
	if dec, err := url.PathUnescape(p); err == nil {
		p = dec
	}
	if strings.Contains(p, `\`) {
		return "", fmt.Errorf("invalid path %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", fmt.Errorf("path traversal is not allowed: %q", p)
		}
	}
	c := path.Clean(p)
	if c != memRoot && !strings.HasPrefix(c, memRoot+"/") {
		return "", fmt.Errorf("path must be inside %s: %q", memRoot, p)
	}
	return c, nil
}

// Handle 执行一条命令。raw 是 tool_use 块里的 input。
func (m *MemTool) Handle(raw json.RawMessage) Result {
	var c Command
	if err := json.Unmarshal(raw, &c); err != nil {
		return errf("Error: invalid memory command")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	switch c.Command {
	case "view":
		return m.view(c)
	case "create":
		return m.create(c)
	case "str_replace":
		return m.strReplace(c)
	case "insert":
		return m.insert(c)
	case "delete":
		return m.delete(c)
	case "rename":
		return m.rename(c)
	}
	return errf("Error: unknown command %s", c.Command)
}

func (m *MemTool) isDir(p string) bool {
	if p == memRoot {
		return true
	}
	for f := range m.files {
		if strings.HasPrefix(f, p+"/") {
			return true
		}
	}
	return false
}

func (m *MemTool) view(c Command) Result {
	p, err := SafePath(c.Path)
	if err != nil {
		return errf("Error: %v", err)
	}
	if content, ok := m.files[p]; ok {
		lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
		from, to := 1, len(lines)
		if len(c.ViewRange) == 2 {
			from = c.ViewRange[0]
			if c.ViewRange[1] != -1 {
				to = c.ViewRange[1]
			}
			if from < 1 || to > len(lines) || from > to {
				return errf("Error: Invalid view_range %v for %s with %d lines", c.ViewRange, p, len(lines))
			}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Here's the content of %s with line numbers:", p)
		for i := from; i <= to; i++ {
			fmt.Fprintf(&b, "\n%6d\t%s", i, lines[i-1]) // 6 位右对齐、制表符分隔、从 1 开始
		}
		return Result{Content: b.String()}
	}
	if !m.isDir(p) {
		return errf("The path %s does not exist. Please provide a valid path.", p)
	}
	// 目录：列出两层以内的文件，带大小
	var rows []string
	total := 0
	for f, content := range m.files {
		if !strings.HasPrefix(f, p+"/") {
			continue
		}
		total += len(content)
		if strings.Count(strings.TrimPrefix(f, p+"/"), "/") < 2 {
			rows = append(rows, humanSize(len(content))+"\t"+f)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return strings.Split(rows[i], "\t")[1] < strings.Split(rows[j], "\t")[1] })
	out := fmt.Sprintf("Here're the files and directories up to 2 levels deep in %s, excluding hidden items and node_modules:\n%s\t%s", p, humanSize(total), p)
	for _, r := range rows {
		out += "\n" + r
	}
	return Result{Content: out}
}

func humanSize(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d", n)
	}
	return fmt.Sprintf("%.1fK", float64(n)/1024)
}

func (m *MemTool) write(p, content string) Result {
	if m.Redact != nil {
		content = m.Redact(content)
	}
	if m.MaxFileChars > 0 && len([]rune(content)) > m.MaxFileChars {
		return errf("Error: File %s would exceed the size limit of %d characters", p, m.MaxFileChars)
	}
	m.files[p] = content
	return Result{}
}

func (m *MemTool) create(c Command) Result {
	p, err := SafePath(c.Path)
	if err != nil {
		return errf("Error: %v", err)
	}
	if p == memRoot || m.isDir(p) {
		return errf("Error: %s is a directory", p)
	}
	// 文档：参考行为是“已存在就报错”，但模型的工具描述说 create 会“创建或覆盖”，覆盖也是合法实现。这里选择覆盖。
	if r := m.write(p, c.FileText); r.IsError {
		return r
	}
	return Result{Content: "File created successfully at: " + p}
}

func (m *MemTool) strReplace(c Command) Result {
	p, err := SafePath(c.Path)
	if err != nil {
		return errf("Error: %v", err)
	}
	content, ok := m.files[p]
	if !ok {
		return errf("Error: The path %s does not exist. Please provide a valid path.", p)
	}
	n := strings.Count(content, c.OldStr)
	if c.OldStr == "" || n == 0 {
		return errf("No replacement was performed, old_str `%s` did not appear verbatim in %s.", c.OldStr, p)
	}
	if n > 1 {
		var lines []string
		for i, l := range strings.Split(content, "\n") {
			if strings.Contains(l, c.OldStr) {
				lines = append(lines, fmt.Sprint(i+1))
			}
		}
		return errf("No replacement was performed. Multiple occurrences of old_str `%s` in lines: %s. Please ensure it is unique", c.OldStr, strings.Join(lines, ", "))
	}
	if r := m.write(p, strings.Replace(content, c.OldStr, c.NewStr, 1)); r.IsError {
		return r
	}
	return Result{Content: "The memory file has been edited."}
}

func (m *MemTool) insert(c Command) Result {
	p, err := SafePath(c.Path)
	if err != nil {
		return errf("Error: %v", err)
	}
	content, ok := m.files[p]
	if !ok {
		return errf("Error: The path %s does not exist", p)
	}
	lines := strings.Split(content, "\n")
	if c.InsertLine < 0 || c.InsertLine > len(lines) {
		return errf("Error: Invalid `insert_line` parameter: %d. It should be within the range of lines of the file: [0, %d]", c.InsertLine, len(lines))
	}
	ins := strings.TrimSuffix(c.InsertText, "\n")
	lines = append(lines[:c.InsertLine], append([]string{ins}, lines[c.InsertLine:]...)...)
	if r := m.write(p, strings.Join(lines, "\n")); r.IsError {
		return r
	}
	return Result{Content: fmt.Sprintf("The file %s has been edited.", p)}
}

func (m *MemTool) delete(c Command) Result {
	p, err := SafePath(c.Path)
	if err != nil {
		return errf("Error: %v", err)
	}
	if p == memRoot {
		return errf("Error: Cannot delete the %s directory itself", memRoot)
	}
	if _, ok := m.files[p]; ok {
		delete(m.files, p)
		return Result{Content: "Successfully deleted " + p}
	}
	if !m.isDir(p) {
		return errf("Error: The path %s does not exist", p)
	}
	for f := range m.files { // 目录：递归删除
		if strings.HasPrefix(f, p+"/") {
			delete(m.files, f)
		}
	}
	return Result{Content: "Successfully deleted " + p}
}

func (m *MemTool) rename(c Command) Result {
	from, err := SafePath(c.OldPath)
	if err != nil {
		return errf("Error: %v", err)
	}
	to, err := SafePath(c.NewPath)
	if err != nil {
		return errf("Error: %v", err)
	}
	if from == memRoot {
		return errf("Error: Cannot rename the %s directory itself", memRoot)
	}
	if _, ok := m.files[to]; ok || m.isDir(to) {
		return errf("Error: The destination %s already exists", to)
	}
	if content, ok := m.files[from]; ok {
		m.files[to] = content
		delete(m.files, from)
		return Result{Content: fmt.Sprintf("Successfully renamed %s to %s", from, to)}
	}
	if !m.isDir(from) {
		return errf("Error: The path %s does not exist", from)
	}
	for f, content := range m.files {
		if strings.HasPrefix(f, from+"/") {
			m.files[to+strings.TrimPrefix(f, from)] = content
			delete(m.files, f)
		}
	}
	return Result{Content: fmt.Sprintf("Successfully renamed %s to %s", from, to)}
}

var (
	phoneRe = regexp.MustCompile(`\b1[3-9]\d{9}\b`)
	idRe    = regexp.MustCompile(`\b\d{17}[\dXx]\b`)
)

// RedactPII 是一个最小的写入前清洗：把手机号和身份证号换成占位符。
// 模型通常会拒绝把敏感信息写进记忆，但文档建议在处理器里再加一道校验，因为模型的拒绝不是保证。
func RedactPII(s string) string {
	s = idRe.ReplaceAllString(s, "[身份证号]")
	return phoneRe.ReplaceAllString(s, "[手机号]")
}
