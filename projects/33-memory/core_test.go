package memory

import (
	"encoding/json"
	"strings"
	"testing"
)

// ---------- memory 工具 ----------

func call(t *testing.T, m *MemTool, cmd map[string]any) Result {
	t.Helper()
	raw, _ := json.Marshal(cmd)
	return m.Handle(raw)
}

func TestSafePathRejectsTraversal(t *testing.T) {
	for _, p := range []string{
		"/memories/../../secrets.env",
		"/memories/%2e%2e/%2e%2e/etc/passwd",
		"/memories/..%2fsecrets",
		`/memories\..\secrets`,
		"/etc/passwd",
		"/memoriesX/notes.md",
		"memories/notes.md",
	} {
		if _, err := SafePath(p); err == nil {
			t.Fatalf("%q should be rejected", p)
		}
	}
	for in, want := range map[string]string{"/memories": "/memories", "/memories/a//b.md": "/memories/a/b.md", "/memories/./a.md": "/memories/a.md"} {
		if got, err := SafePath(in); err != nil || got != want {
			t.Fatalf("%q: %q %v", in, got, err)
		}
	}
}

func TestMemToolViewFormats(t *testing.T) {
	m := NewMemTool()
	r := call(t, m, map[string]any{"command": "view", "path": "/memories"})
	if r.IsError || !strings.HasPrefix(r.Content, "Here're the files and directories up to 2 levels deep in /memories") {
		t.Fatalf("empty root view should not be an error: %+v", r)
	}
	call(t, m, map[string]any{"command": "create", "path": "/memories/user.md", "file_text": "城市：北京\n饮食：不吃辣\n"})
	r = call(t, m, map[string]any{"command": "view", "path": "/memories/user.md"})
	want := "Here's the content of /memories/user.md with line numbers:\n     1\t城市：北京\n     2\t饮食：不吃辣"
	if r.Content != want {
		t.Fatalf("got %q", r.Content)
	}
	r = call(t, m, map[string]any{"command": "view", "path": "/memories/user.md", "view_range": []int{2, -1}})
	if !strings.HasSuffix(r.Content, "     2\t饮食：不吃辣") || strings.Contains(r.Content, "北京") {
		t.Fatalf("range: %q", r.Content)
	}
	r = call(t, m, map[string]any{"command": "view", "path": "/memories"})
	if !strings.Contains(r.Content, "\t/memories/user.md") {
		t.Fatalf("listing: %q", r.Content)
	}
	if r := call(t, m, map[string]any{"command": "view", "path": "/memories/nope.md"}); !r.IsError {
		t.Fatal("missing file should be an error")
	}
}

func TestMemToolEdits(t *testing.T) {
	m := NewMemTool()
	call(t, m, map[string]any{"command": "create", "path": "/memories/user.md", "file_text": "城市：北京\n备注：无\n备注：无"})
	if r := call(t, m, map[string]any{"command": "str_replace", "path": "/memories/user.md", "old_str": "备注：无", "new_str": "x"}); !r.IsError || !strings.Contains(r.Content, "Multiple occurrences") || !strings.Contains(r.Content, "lines: 2, 3") {
		t.Fatalf("duplicate: %+v", r)
	}
	if r := call(t, m, map[string]any{"command": "str_replace", "path": "/memories/user.md", "old_str": "城市：北京", "new_str": "城市：上海"}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := call(t, m, map[string]any{"command": "insert", "path": "/memories/user.md", "insert_line": 0, "insert_text": "# 用户\n"}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := call(t, m, map[string]any{"command": "insert", "path": "/memories/user.md", "insert_line": 99, "insert_text": "x"}); !r.IsError || !strings.Contains(r.Content, "[0, 4]") {
		t.Fatalf("bad insert line: %+v", r)
	}
	if got := m.files["/memories/user.md"]; got != "# 用户\n城市：上海\n备注：无\n备注：无" {
		t.Fatalf("%q", got)
	}
	call(t, m, map[string]any{"command": "create", "path": "/memories/old/a.md", "file_text": "a"})
	if r := call(t, m, map[string]any{"command": "rename", "old_path": "/memories/old/a.md", "new_path": "/memories/user.md"}); !r.IsError {
		t.Fatal("rename onto an existing file must fail")
	}
	if r := call(t, m, map[string]any{"command": "rename", "old_path": "/memories/old", "new_path": "/memories/archive"}); r.IsError || m.files["/memories/archive/a.md"] != "a" {
		t.Fatalf("rename dir: %+v", r)
	}
	if r := call(t, m, map[string]any{"command": "delete", "path": "/memories"}); !r.IsError {
		t.Fatal("deleting the root must fail")
	}
	if r := call(t, m, map[string]any{"command": "delete", "path": "/memories/archive"}); r.IsError || len(m.files) != 1 {
		t.Fatalf("delete dir: %+v %v", r, m.files)
	}
	if r := call(t, m, map[string]any{"command": "create", "path": "/memories/../x.md", "file_text": "x"}); !r.IsError {
		t.Fatal("traversal on create")
	}
}

func TestMemToolRedactsAndCaps(t *testing.T) {
	m := NewMemTool()
	m.Redact = RedactPII
	m.MaxFileChars = 40
	call(t, m, map[string]any{"command": "create", "path": "/memories/u.md", "file_text": "手机 13812345678，身份证 11010519491231002X"})
	got := m.files["/memories/u.md"]
	if strings.Contains(got, "13812345678") || strings.Contains(got, "1101051949") || !strings.Contains(got, "[手机号]") {
		t.Fatalf("not redacted: %q", got)
	}
	if r := call(t, m, map[string]any{"command": "create", "path": "/memories/big.md", "file_text": strings.Repeat("字", 41)}); !r.IsError {
		t.Fatal("size cap")
	}
}

// ---------- 语义记忆 ----------

func extractAll() (*NoteStore, *FactStore) {
	ns, fs := &NoteStore{}, &FactStore{}
	for _, m := range Dialogue {
		if fx := ExtractFacts(m.Text, m.At); len(fx) > 0 {
			ns.Add(m.Text, m.At)
			for _, f := range fx {
				fs.Upsert(f)
			}
		}
	}
	return ns, fs
}

func TestExtractFacts(t *testing.T) {
	got := ExtractFacts("我的截止日期改到了12月27日，客户那边需求有变化。", 120)
	if len(got) != 1 || got[0].Attr != "截止日期" || got[0].Value != "12月27日" {
		t.Fatalf("%+v", got)
	}
	if got := ExtractFacts("我搬到上海了，下周开始在新办公室上班。", 96); len(got) != 1 || got[0].Value != "上海" {
		t.Fatalf("%+v", got)
	}
}

func TestAppendOnlyNotesReturnStaleFacts(t *testing.T) {
	ns, fs := extractAll()
	stale, right := 0, 0
	for _, p := range Probes {
		top := ns.Search(p.Question, 1)[0].Text
		cur, _ := fs.Current("用户", AttrOf(p.Question))
		t.Logf("%s 只追加的笔记：%q；按键更新：%s", p.Question, top, cur.Value)
		if contains(top, p.Stale) {
			stale++
		}
		if cur.Value == p.Answer {
			right++
		}
	}
	if stale != 2 || right != len(Probes) {
		t.Fatalf("stale %d right %d", stale, right)
	}
}

func TestFactHistory(t *testing.T) {
	_, fs := extractAll()
	if f, _ := fs.AsOf("用户", "城市", 50); f.Value != "北京" {
		t.Fatalf("as of hour 50: %+v", f)
	}
	if f, _ := fs.AsOf("用户", "城市", 100); f.Value != "上海" {
		t.Fatalf("as of hour 100: %+v", f)
	}
	n := 0
	for _, f := range fs.Facts {
		if f.Attr == "城市" {
			n++
		}
	}
	if n != 2 {
		t.Fatal("old value should be kept with an end time, not deleted")
	}
	before := len(fs.Facts)
	fs.Upsert(Fact{Subject: "用户", Attr: "城市", Value: "上海", From: 300})
	if len(fs.Facts) != before {
		t.Fatal("repeating the same value should not add a row")
	}
}

// ---------- 情景记忆 ----------

func freshEpisodes() *Episodes {
	e := NewEpisodes()
	for _, x := range EpisodeScript {
		e.Add(x.At, x.Text, x.Importance)
	}
	return e
}

func TestRetrievalWeights(t *testing.T) {
	cases := []struct {
		name string
		w    Weights
		want int
	}{
		{"只看相关性", Weights{0, 0, 1}, 2},
		{"只看新近度", Weights{1, 0, 0}, 0},
		{"只看重要性", Weights{0, 1, 0}, 1},
		{"相关性 + 重要性（不看新近度）", Weights{0, 1, 1}, 2},
		{"论文的 1:1:1", Weights{1, 1, 1}, 2},
		{"新近度 1、重要性 2、相关性 2", Weights{1, 2, 2}, 3},
	}
	for _, c := range cases {
		ok := 0
		var tops []string
		for _, p := range EpisodeProbes {
			top := freshEpisodes().Retrieve(p.Question, 250, 3, c.w)[0].Text
			tops = append(tops, string([]rune(top)[:10]))
			if contains(top, p.Want) {
				ok++
			}
		}
		t.Logf("%s：%d/3 %v", c.name, ok, tops)
		if ok != c.want {
			t.Fatalf("%s: %d", c.name, ok)
		}
	}
}

func TestRetrievalRefreshesRecency(t *testing.T) {
	e := freshEpisodes()
	r := e.Retrieve("改数据库之前有什么要注意的？", 250, 1, Weights{1, 2, 2})
	if r[0].ID != 1 || e.Events[0].LastAccess != 250 {
		t.Fatalf("%+v", r[0])
	}
	// 被检索过的记忆，新近度回到最高：下次哪怕问题无关，它也更容易浮上来
	again := e.Retrieve("今天天气", 251, 10, Weights{1, 0, 0})
	if again[0].ID != 1 {
		t.Fatalf("expected the just-accessed memory to be the most recent, got %d", again[0].ID)
	}
}

func TestForget(t *testing.T) {
	e := freshEpisodes()
	removed := e.Forget(250, 0.1, 9)
	var left []string
	for _, ev := range e.Events {
		left = append(left, string([]rune(ev.Text)[:8]))
	}
	t.Logf("删掉 %d 条，剩下 %v", removed, left)
	if !contains(e.Events[0].Text, "绝对不能直接改") {
		t.Fatal("importance >= 9 must be kept")
	}
	for _, ev := range e.Events {
		if contains(ev.Text, "npm 代理") {
			t.Fatal("old and unimportant should be forgotten")
		}
	}
}

// ---------- 上下文队列 ----------

func runContext(window, summaryCap int, hook bool) (*Context, *FactStore) {
	c := NewContext(window, summaryCap)
	fs := &FactStore{}
	if hook {
		c.OnPressure = func(q []Msg) {
			for _, m := range q {
				for _, f := range ExtractFacts(m.Text, m.At) {
					fs.Upsert(f)
				}
			}
		}
	}
	for _, m := range Dialogue {
		c.Add(m)
	}
	return c, fs
}

func answered(c *Context, fs *FactStore) (int, int) {
	right, stale := 0, 0
	txt := c.Text()
	for _, p := range Probes {
		f, ok := fs.Current("用户", AttrOf(p.Question))
		if contains(txt, p.Answer) || (ok && f.Value == p.Answer) {
			right++
		}
		if contains(txt, p.Stale) {
			stale++
		}
	}
	return right, stale
}

func TestContextPressureAndEviction(t *testing.T) {
	type row struct {
		cap  int
		hook bool
		want int
	}
	for _, r := range []row{{0, false, 2}, {60, false, 1}, {120, false, 2}, {0, true, 4}, {60, true, 4}} {
		c, fs := runContext(300, r.cap, r.hook)
		right, stale := answered(c, fs)
		t.Logf("摘要容量 %3d，压力提醒时写记忆=%v：清空 %d 次，答对 %d/4，上下文里有旧值 %d 处，回忆存储 %d 条",
			r.cap, r.hook, c.Flushes, right, stale, len(c.Recall))
		if right != r.want {
			t.Fatalf("cap %d hook %v: %d", r.cap, r.hook, right)
		}
		if c.Size() > c.Window {
			t.Fatal("context over window")
		}
		if len(c.Recall)+len(c.Queue) != len(Dialogue) {
			t.Fatal("evicted messages must stay in recall storage")
		}
	}
}
