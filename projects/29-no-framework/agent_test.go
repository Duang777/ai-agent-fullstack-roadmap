package noframework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------- 测试夹具 ----------

type turn struct {
	text  string
	calls []ToolCall
	err   error
}

func say(s string) turn { return turn{text: s} }
func call(id, name, args string) turn {
	return turn{calls: []ToolCall{{ID: id, Name: name, Args: json.RawMessage(args)}}}
}
func fail(err error) turn { return turn{err: err} }

type scripted struct {
	mu       sync.Mutex
	turns    []turn
	requests []Request
}

func (m *scripted) Generate(_ context.Context, req Request) (Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := req
	cp.Messages = append([]Message(nil), req.Messages...)
	m.requests = append(m.requests, cp)
	if len(m.turns) == 0 {
		return Response{}, errors.New("script exhausted")
	}
	t := m.turns[0]
	m.turns = m.turns[1:]
	if t.err != nil {
		return Response{}, t.err
	}
	return Response{Message: Message{Text: t.text, ToolCalls: t.calls}, Usage: Usage{InputTokens: 10, OutputTokens: 5}}, nil
}

func (m *scripted) calls() int { m.mu.Lock(); defer m.mu.Unlock(); return len(m.requests) }

// 模型第 n 次调用时看到的最后一条消息
func (m *scripted) lastSeen(n int) Message {
	msgs := m.requests[n].Messages
	return msgs[len(msgs)-1]
}

type shop struct {
	mu       sync.Mutex
	orders   map[string]int
	refunds  []string
	lookups  atomic.Int32
	inFlight atomic.Int32
	peak     atomic.Int32
	delay    time.Duration
}

func newShop() *shop { return &shop{orders: map[string]int{"A1": 120, "A2": 800, "A3": 60}} }

func (s *shop) tools() []Tool {
	type lookupArgs struct {
		OrderID string `json:"orderId"`
	}
	type refundArgs struct {
		OrderID string `json:"orderId"`
		Amount  int    `json:"amount"`
	}
	return []Tool{
		{
			Spec: ToolSpec{Name: "lookup_order", Description: "按订单号查询订单金额",
				Schema: json.RawMessage(`{"type":"object","properties":{"orderId":{"type":"string"}},"required":["orderId"],"additionalProperties":false}`)},
			Run: func(ctx context.Context, raw json.RawMessage) (string, error) {
				a, err := Decode[lookupArgs](raw)
				if err != nil {
					return "", err
				}
				s.lookups.Add(1)
				n := s.inFlight.Add(1)
				defer s.inFlight.Add(-1)
				for {
					p := s.peak.Load()
					if n <= p || s.peak.CompareAndSwap(p, n) {
						break
					}
				}
				if s.delay > 0 {
					select {
					case <-time.After(s.delay):
					case <-ctx.Done():
						return "", ctx.Err()
					}
				}
				s.mu.Lock()
				amt, ok := s.orders[a.OrderID]
				s.mu.Unlock()
				if !ok {
					return "", fmt.Errorf("订单 %s 不存在", a.OrderID)
				}
				return fmt.Sprintf(`{"orderId":%q,"amount":%d}`, a.OrderID, amt), nil
			},
		},
		{
			Spec: ToolSpec{Name: "refund", Description: "给订单退款",
				Schema: json.RawMessage(`{"type":"object","properties":{"orderId":{"type":"string"},"amount":{"type":"integer"}},"required":["orderId","amount"],"additionalProperties":false}`)},
			Run: func(_ context.Context, raw json.RawMessage) (string, error) {
				a, err := Decode[refundArgs](raw)
				if err != nil {
					return "", err
				}
				s.mu.Lock()
				defer s.mu.Unlock()
				s.refunds = append(s.refunds, fmt.Sprintf("%s:%d", a.OrderID, a.Amount))
				return "已退款", nil
			},
			NeedsApproval: func(raw json.RawMessage) bool {
				a, err := Decode[refundArgs](raw)
				return err == nil && a.Amount > 500
			},
		},
	}
}

func (s *shop) refundLog() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.refunds...)
}

func newAgent(m Model, s *shop) *Agent {
	return &Agent{Model: m, System: "你是客服 agent", Tools: s.tools(), MaxSteps: 10}
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("got  %s\nwant %s", g, w)
	}
}

// ---------- 循环 ----------

func TestLoopRunsToolsAndAnswers(t *testing.T) {
	s := newShop()
	m := &scripted{turns: []turn{call("c1", "lookup_order", `{"orderId":"A1"}`), say("订单 A1 金额 120")}}
	st := NewState("查 A1")
	r, err := newAgent(m, s).Run(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, r, Result{Stop: StopDone, Text: "订单 A1 金额 120", Steps: 2, Usage: Usage{20, 10}})
	if m.requests[0].System != "你是客服 agent" || len(m.requests[0].Tools) != 2 {
		t.Fatalf("system/tools not sent: %+v", m.requests[0])
	}
	roles := []Role{}
	for _, msg := range st.Messages {
		roles = append(roles, msg.Role)
	}
	equal(t, roles, []Role{RoleUser, RoleAssistant, RoleTool, RoleAssistant})
	equal(t, m.lastSeen(1).ToolResults, []ToolResult{{CallID: "c1", Name: "lookup_order", Content: `{"orderId":"A1","amount":120}`}})
}

func TestMaxStepsIsAnErrorNotAnEmptyAnswer(t *testing.T) {
	s := newShop()
	m := &scripted{turns: []turn{
		call("c1", "lookup_order", `{"orderId":"A1"}`),
		call("c2", "lookup_order", `{"orderId":"A2"}`),
		call("c3", "lookup_order", `{"orderId":"A3"}`),
		say("不会用到"),
	}}
	a := newAgent(m, s)
	a.MaxSteps = 2
	r, err := a.Run(context.Background(), NewState("q"))
	if !errors.Is(err, ErrMaxSteps) || r.Stop != StopMaxSteps {
		t.Fatalf("want ErrMaxSteps, got %v %+v", err, r)
	}
	// 和 4.5 课三个框架一样：模型调用 2 次，第 2 步的工具也执行了
	if m.calls() != 2 || s.lookups.Load() != 2 {
		t.Fatalf("calls=%d lookups=%d", m.calls(), s.lookups.Load())
	}
}

func TestTokenBudget(t *testing.T) {
	s := newShop()
	m := &scripted{turns: []turn{call("c1", "lookup_order", `{"orderId":"A1"}`), call("c2", "lookup_order", `{"orderId":"A1"}`), say("x")}}
	a := newAgent(m, s)
	a.MaxTokens = 20 // 每次调用 15
	r, err := a.Run(context.Background(), NewState("q"))
	if !errors.Is(err, ErrBudget) || r.Stop != StopBudget || m.calls() != 2 || r.Usage.Total() != 30 {
		t.Fatalf("err=%v r=%+v calls=%d", err, r, m.calls())
	}
}

func TestErrorsGoBackToTheModel(t *testing.T) {
	s := newShop()
	m := &scripted{turns: []turn{
		call("c1", "lookup_order", `{"orderId":"Z9"}`),
		call("c2", "cancel_order", `{}`),
		call("c3", "lookup_order", `{"orderId":9}`),
		call("c4", "lookup_order", `{"orderId":"A1","extra":1}`),
		say("转人工"),
	}}
	r, err := newAgent(m, s).Run(context.Background(), NewState("q"))
	if err != nil || r.Text != "转人工" {
		t.Fatal(err, r)
	}
	want := []string{
		"订单 Z9 不存在",
		`unknown tool "cancel_order"; available tools: lookup_order, refund`,
		"invalid arguments: json: cannot unmarshal number into Go struct field lookupArgs.orderId of type string",
		`invalid arguments: json: unknown field "extra"`,
	}
	for i, w := range want {
		got := m.lastSeen(i + 1).ToolResults[0]
		if !got.IsError || got.Content != w {
			t.Fatalf("step %d: got %+v want %q", i+1, got, w)
		}
	}
}

func TestToolPanicAndTimeoutAreContained(t *testing.T) {
	s := newShop()
	s.delay = time.Second
	tools := append(s.tools(), Tool{
		Spec: ToolSpec{Name: "boom"},
		Run:  func(context.Context, json.RawMessage) (string, error) { panic("nil map") },
	})
	m := &scripted{turns: []turn{
		{calls: []ToolCall{{ID: "c1", Name: "boom"}, {ID: "c2", Name: "lookup_order", Args: json.RawMessage(`{"orderId":"A1"}`)}}},
		say("都失败了"),
	}}
	a := &Agent{Model: m, Tools: tools, MaxSteps: 5, ToolTimeout: 20 * time.Millisecond}
	start := time.Now()
	r, err := a.Run(context.Background(), NewState("q"))
	if err != nil || r.Text != "都失败了" {
		t.Fatal(err, r)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("timeout not applied")
	}
	equal(t, m.lastSeen(1).ToolResults, []ToolResult{
		{CallID: "c1", Name: "boom", Content: "tool panicked: nil map", IsError: true},
		{CallID: "c2", Name: "lookup_order", Content: "tool timed out after 20ms", IsError: true},
	})
}

func TestConcurrencyLimitAndResultOrder(t *testing.T) {
	for _, tc := range []struct{ limit, peak int32 }{{0, 3}, {1, 1}, {2, 2}} {
		s := newShop()
		s.delay = 15 * time.Millisecond
		m := &scripted{turns: []turn{
			{calls: []ToolCall{
				{ID: "c1", Name: "lookup_order", Args: json.RawMessage(`{"orderId":"A1"}`)},
				{ID: "c2", Name: "lookup_order", Args: json.RawMessage(`{"orderId":"A2"}`)},
				{ID: "c3", Name: "lookup_order", Args: json.RawMessage(`{"orderId":"A3"}`)},
			}},
			say("ok"),
		}}
		a := newAgent(m, s)
		a.Concurrency = int(tc.limit)
		if _, err := a.Run(context.Background(), NewState("q")); err != nil {
			t.Fatal(err)
		}
		if s.peak.Load() != tc.peak {
			t.Fatalf("limit %d: peak %d want %d", tc.limit, s.peak.Load(), tc.peak)
		}
		ids := []string{}
		for _, r := range m.lastSeen(1).ToolResults {
			ids = append(ids, r.CallID)
		}
		equal(t, ids, []string{"c1", "c2", "c3"})
	}
}

func TestRetryOnlyRetryableErrors(t *testing.T) {
	s := newShop()
	var slept []time.Duration
	sleep := func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }

	m := &scripted{turns: []turn{fail(&RetryableError{errors.New("429")}), fail(&RetryableError{errors.New("503")}), say("好了")}}
	a := newAgent(m, s)
	a.MaxRetries, a.Sleep = 2, sleep
	var events []StepEvent
	a.OnStep = func(e StepEvent) { events = append(events, e) }
	r, err := a.Run(context.Background(), NewState("q"))
	if err != nil || r.Text != "好了" || r.Steps != 1 {
		t.Fatal(err, r)
	}
	equal(t, slept, []time.Duration{200 * time.Millisecond, 400 * time.Millisecond})
	if len(events) != 1 || events[0].Retries != 2 {
		t.Fatalf("events %+v", events)
	}

	m2 := &scripted{turns: []turn{fail(errors.New("400 invalid request")), say("x")}}
	a2 := newAgent(m2, s)
	a2.MaxRetries, a2.Sleep = 3, sleep
	if _, err := a2.Run(context.Background(), NewState("q")); err == nil || m2.calls() != 1 {
		t.Fatalf("non-retryable error should fail at once: %v calls=%d", err, m2.calls())
	}

	m3 := &scripted{turns: []turn{fail(&RetryableError{errors.New("429")}), fail(&RetryableError{errors.New("429")}), say("x")}}
	a3 := newAgent(m3, s)
	a3.MaxRetries, a3.Sleep = 1, sleep
	_, err = a3.Run(context.Background(), NewState("q"))
	if err == nil || !strings.Contains(err.Error(), "after 2 attempt(s)") {
		t.Fatalf("got %v", err)
	}
}

// ---------- 审批与状态 ----------

func approveAll(t *testing.T, st *State, approved bool, reason string) {
	t.Helper()
	for _, p := range st.Undecided() {
		if err := st.Decide(p.Call.ID, p.Fingerprint, Decision{Approved: approved, Reason: reason}); err != nil {
			t.Fatal(err)
		}
	}
}

// 把状态序列化再读回来，模拟请求落到另一台机器
func roundTrip(t *testing.T, st *State) *State {
	t.Helper()
	b, err := st.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	out, err := UnmarshalState(b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestApprovalAcrossInstances(t *testing.T) {
	s := newShop()
	st := NewState("给 A2 退 800")
	r, err := newAgent(&scripted{turns: []turn{call("c1", "refund", `{"orderId":"A2","amount":800}`)}}, s).Run(context.Background(), st)
	if err != nil || r.Stop != StopApproval || len(s.refundLog()) != 0 {
		t.Fatal(err, r)
	}
	pend := st.Undecided()
	if len(pend) != 1 || pend[0].Call.Name != "refund" {
		t.Fatalf("pending %+v", pend)
	}

	st2 := roundTrip(t, st)
	approveAll(t, st2, true, "")
	m2 := &scripted{turns: []turn{say("已退款 800")}}
	r2, err := newAgent(m2, s).Run(context.Background(), st2)
	if err != nil || r2.Text != "已退款 800" || m2.calls() != 1 {
		t.Fatal(err, r2)
	}
	equal(t, s.refundLog(), []string{"A2:800"})
	if len(st2.Pending) != 0 {
		t.Fatalf("pending not cleared: %+v", st2.Pending)
	}
}

func TestDenialReachesTheModelWithReason(t *testing.T) {
	s := newShop()
	st := NewState("退 800")
	newAgent(&scripted{turns: []turn{call("c1", "refund", `{"orderId":"A2","amount":800}`)}}, s).Run(context.Background(), st)
	approveAll(t, st, false, "超过单笔额度")
	m := &scripted{turns: []turn{say("没批下来")}}
	if _, err := newAgent(m, s).Run(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	equal(t, m.lastSeen(0).ToolResults, []ToolResult{{CallID: "c1", Name: "refund", Content: "not approved: 超过单笔额度", IsError: true}})
	if len(s.refundLog()) != 0 {
		t.Fatal("refund executed")
	}
}

func TestTamperedStateIsRejected(t *testing.T) {
	s := newShop()
	st := NewState("退 800")
	newAgent(&scripted{turns: []turn{call("c1", "refund", `{"orderId":"A2","amount":800}`)}}, s).Run(context.Background(), st)
	fp := st.Undecided()[0].Fingerprint // 审批界面展示的是 A2

	// 情况 1：决定送来的指纹和待审批的参数对不上
	if err := st.Decide("c1", fingerprint("refund", []byte(`{"orderId":"B9","amount":800}`)), Decision{Approved: true}); err == nil {
		t.Fatal("mismatched fingerprint accepted")
	}
	// 情况 2：批准之后，存储里的对话被改了
	if err := st.Decide("c1", fp, Decision{Approved: true}); err != nil {
		t.Fatal(err)
	}
	b, _ := st.Marshal()
	tampered, _ := UnmarshalState([]byte(strings.Replace(string(b), `"orderId":"A2"`, `"orderId":"B9"`, 1)))
	_, err := newAgent(&scripted{turns: []turn{say("?")}}, s).Run(context.Background(), tampered)
	if err == nil || !strings.Contains(err.Error(), "arguments changed") {
		t.Fatalf("got %v", err)
	}
	if len(s.refundLog()) != 0 {
		t.Fatal("tampered refund executed")
	}
}

func TestMixedStepRunsSafeCallsOnceAndWaits(t *testing.T) {
	s := newShop()
	st := NewState("查 A1，再给 A2 退 800")
	m := &scripted{turns: []turn{{calls: []ToolCall{
		{ID: "c1", Name: "lookup_order", Args: json.RawMessage(`{"orderId":"A1"}`)},
		{ID: "c2", Name: "refund", Args: json.RawMessage(`{"orderId":"A2","amount":800}`)},
	}}}}
	r, _ := newAgent(m, s).Run(context.Background(), st)
	if r.Stop != StopApproval || s.lookups.Load() != 1 {
		t.Fatalf("r=%+v lookups=%d", r, s.lookups.Load())
	}
	// 还没决定就再跑一次：不会重复执行查询，也不会调模型
	m2 := &scripted{}
	r, _ = newAgent(m2, s).Run(context.Background(), st)
	if r.Stop != StopApproval || s.lookups.Load() != 1 || m2.calls() != 0 {
		t.Fatalf("second run: r=%+v lookups=%d calls=%d", r, s.lookups.Load(), m2.calls())
	}
	approveAll(t, st, true, "")
	m3 := &scripted{turns: []turn{say("好了")}}
	if _, err := newAgent(m3, s).Run(context.Background(), roundTrip(t, st)); err != nil {
		t.Fatal(err)
	}
	if s.lookups.Load() != 1 {
		t.Fatal("lookup ran twice")
	}
	ids := []string{}
	for _, r := range m3.lastSeen(0).ToolResults {
		ids = append(ids, r.CallID)
	}
	equal(t, ids, []string{"c1", "c2"}) // 结果按调用顺序，在同一条 tool 消息里
	equal(t, s.refundLog(), []string{"A2:800"})
}

func TestResumeAfterCrashDoesNotRepeatSideEffects(t *testing.T) {
	// 模拟：退款已经执行、结果记进了 Done，但工具结果还没写进对话，进程就停了
	s := newShop()
	ctx, cancel := context.WithCancel(context.Background())
	tools := s.tools()
	refund := tools[1].Run
	tools[1].Run = func(c context.Context, raw json.RawMessage) (string, error) {
		out, err := refund(c, raw)
		cancel() // 执行完立刻“断电”
		return out, err
	}
	st := NewState("退 60")
	a := &Agent{Model: &scripted{turns: []turn{call("c1", "refund", `{"orderId":"A3","amount":60}`)}}, Tools: tools, MaxSteps: 5}
	if _, err := a.Run(ctx, st); !errors.Is(err, context.Canceled) {
		t.Fatalf("want canceled, got %v", err)
	}
	if last := st.Messages[len(st.Messages)-1]; last.Role != RoleAssistant {
		t.Fatalf("tool results should not be appended yet, last=%+v", last)
	}
	saved := roundTrip(t, st)

	m := &scripted{turns: []turn{say("已退 60")}}
	r, err := newAgent(m, s).Run(context.Background(), saved)
	if err != nil || r.Text != "已退 60" {
		t.Fatal(err, r)
	}
	equal(t, s.refundLog(), []string{"A3:60"}) // 只退了一次
	equal(t, m.lastSeen(0).ToolResults, []ToolResult{{CallID: "c1", Name: "refund", Content: "已退款"}})
}

func TestCancelStopsInFlightTools(t *testing.T) {
	s := newShop()
	s.delay = time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	m := &scripted{turns: []turn{call("c1", "lookup_order", `{"orderId":"A1"}`), say("x")}}
	start := time.Now()
	_, err := newAgent(m, s).Run(ctx, NewState("q"))
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 500*time.Millisecond || m.calls() != 1 {
		t.Fatalf("err=%v elapsed=%s calls=%d", err, time.Since(start), m.calls())
	}
}

// ---------- provider 翻译 ----------

func sampleRequest() Request {
	return Request{
		System: "你是客服",
		Messages: []Message{
			{Role: RoleUser, Text: "查 A1"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", Name: "lookup_order", Args: json.RawMessage(`{"orderId":"A1"}`)}}},
			{Role: RoleTool, ToolResults: []ToolResult{{CallID: "c1", Name: "lookup_order", Content: "订单不存在", IsError: true}}},
		},
		Tools: []ToolSpec{{Name: "lookup_order", Description: "查订单", Schema: json.RawMessage(`{"type":"object"}`)}},
	}
}

func TestAnthropicEncoding(t *testing.T) {
	b, _ := json.Marshal(AnthropicBody(sampleRequest()))
	want := `{"messages":[{"content":"查 A1","role":"user"},{"content":[{"id":"c1","input":{"orderId":"A1"},"name":"lookup_order","type":"tool_use"}],"role":"assistant"},{"content":[{"content":"订单不存在","is_error":true,"tool_use_id":"c1","type":"tool_result"}],"role":"user"}],"system":"你是客服","tools":[{"description":"查订单","input_schema":{"type":"object"},"name":"lookup_order"}]}`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
}

func TestOpenAIResponsesEncoding(t *testing.T) {
	b, _ := json.Marshal(OpenAIResponsesBody(sampleRequest()))
	want := `{"input":[{"content":"查 A1","role":"user"},{"arguments":"{\"orderId\":\"A1\"}","call_id":"c1","name":"lookup_order","type":"function_call"},{"call_id":"c1","output":"ERROR: 订单不存在","type":"function_call_output"}],"instructions":"你是客服","tools":[{"description":"查订单","name":"lookup_order","parameters":{"type":"object"},"type":"function"}]}`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
}
