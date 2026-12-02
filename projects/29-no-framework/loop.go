package noframework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Stop 说明循环为什么结束。和 AI SDK 的 stoppedBy 一个意思，但这里每种截断都同时返回一个错误，调用方没法装作没看见。
type Stop string

const (
	StopDone     Stop = "done"      // 模型给了不带工具调用的回答
	StopMaxSteps Stop = "max_steps" // 撞到步数上限
	StopBudget   Stop = "budget"    // 撞到 token 预算
	StopApproval Stop = "approval"  // 有调用等人审批
)

var (
	ErrMaxSteps = errors.New("agent stopped: step limit reached")
	ErrBudget   = errors.New("agent stopped: token budget exhausted")
)

type Result struct {
	Stop  Stop
	Text  string
	Steps int
	Usage Usage
}

// RetryableError 包住可以重试的模型错误（429、5xx、连接重置）。provider 适配层负责判断。
type RetryableError struct{ Err error }

func (e *RetryableError) Error() string { return "retryable: " + e.Err.Error() }
func (e *RetryableError) Unwrap() error { return e.Err }

// StepEvent 是每一步结束时交给 OnStep 的信息，接日志、trace、计费都从这里拿。
type StepEvent struct {
	Step    int
	Message Message
	Results []ToolResult
	Usage   Usage
	Retries int
}

type Agent struct {
	Model  Model
	System string
	Tools  []Tool

	MaxSteps  int // 数模型调用次数；0 表示不限，不建议
	MaxTokens int // 累计 input+output；0 表示不限

	Concurrency int           // 同一步里最多同时执行几个工具；0 表示不限
	ToolTimeout time.Duration // 单个工具的超时；0 表示不限

	MaxRetries int                             // 模型调用遇到 RetryableError 时最多重试几次
	Backoff    func(attempt int) time.Duration // nil 时用 200ms * 2^attempt
	Sleep      func(context.Context, time.Duration) error

	OnStep func(StepEvent)
}

func (a *Agent) tool(name string) (Tool, bool) {
	for _, t := range a.Tools {
		if t.Spec.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

func (a *Agent) specs() []ToolSpec {
	out := make([]ToolSpec, len(a.Tools))
	for i, t := range a.Tools {
		out[i] = t.Spec
	}
	return out
}

func (a *Agent) toolNames() string {
	names := make([]string, len(a.Tools))
	for i, t := range a.Tools {
		names[i] = t.Spec.Name
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// Run 从 st 当前的位置继续跑：新对话、审批之后的恢复、崩溃之后的重放，都是同一个入口。
func (a *Agent) Run(ctx context.Context, st *State) (Result, error) {
	result := func(stop Stop, text string) Result {
		return Result{Stop: stop, Text: text, Steps: st.Steps, Usage: st.Usage}
	}

	// 上一步的工具调用还没有结果（等审批，或者执行到一半进程挂了）：先把它们处理完。
	if last := lastMessage(st); last != nil && last.Role == RoleAssistant && len(last.ToolCalls) > 0 {
		waiting, err := a.handleCalls(ctx, st, *last, 0)
		if err != nil {
			return result("", ""), err
		}
		if waiting {
			return result(StopApproval, ""), nil
		}
	}

	for {
		if err := ctx.Err(); err != nil {
			return result("", ""), err
		}
		if a.MaxSteps > 0 && st.Steps >= a.MaxSteps {
			return result(StopMaxSteps, ""), ErrMaxSteps
		}
		if a.MaxTokens > 0 && st.Usage.Total() >= a.MaxTokens {
			return result(StopBudget, ""), ErrBudget
		}

		resp, retries, err := a.generate(ctx, Request{System: a.System, Messages: st.Messages, Tools: a.specs()})
		if err != nil {
			return result("", ""), err
		}
		st.Steps++
		st.Usage.InputTokens += resp.Usage.InputTokens
		st.Usage.OutputTokens += resp.Usage.OutputTokens
		msg := resp.Message
		msg.Role = RoleAssistant
		st.Messages = append(st.Messages, msg)

		if len(msg.ToolCalls) == 0 {
			a.emit(StepEvent{Step: st.Steps, Message: msg, Usage: resp.Usage, Retries: retries})
			return result(StopDone, msg.Text), nil
		}
		waiting, err := a.handleCalls(ctx, st, msg, retries)
		if err != nil {
			return result("", ""), err
		}
		if waiting {
			return result(StopApproval, ""), nil
		}
	}
}

func lastMessage(st *State) *Message {
	if len(st.Messages) == 0 {
		return nil
	}
	return &st.Messages[len(st.Messages)-1]
}

func (a *Agent) emit(ev StepEvent) {
	if a.OnStep != nil {
		a.OnStep(ev)
	}
}

func (a *Agent) generate(ctx context.Context, req Request) (Response, int, error) {
	sleep := a.Sleep
	if sleep == nil {
		sleep = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	backoff := a.Backoff
	if backoff == nil {
		backoff = func(n int) time.Duration { return 200 * time.Millisecond << n }
	}
	for attempt := 0; ; attempt++ {
		resp, err := a.Model.Generate(ctx, req)
		if err == nil {
			return resp, attempt, nil
		}
		var re *RetryableError
		if !errors.As(err, &re) || attempt >= a.MaxRetries {
			return Response{}, attempt, fmt.Errorf("model call failed after %d attempt(s): %w", attempt+1, err)
		}
		if err := sleep(ctx, backoff(attempt)); err != nil {
			return Response{}, attempt, err
		}
	}
}

// handleCalls 处理一条 assistant 消息里的所有工具调用。返回 true 表示有调用在等审批。
func (a *Agent) handleCalls(ctx context.Context, st *State, msg Message, retries int) (bool, error) {
	if st.Done == nil {
		st.Done = map[string]ToolResult{}
	}
	if st.Pending == nil {
		st.Pending = map[string]PendingCall{}
	}

	results := make([]ToolResult, len(msg.ToolCalls))
	var toRun []int
	waiting := false

	for i, c := range msg.ToolCalls {
		if r, ok := st.Done[c.ID]; ok { // 已经执行过：不再执行
			results[i] = r
			continue
		}
		t, ok := a.tool(c.Name)
		if !ok {
			results[i] = ToolResult{CallID: c.ID, Name: c.Name, IsError: true,
				Content: fmt.Sprintf("unknown tool %q; available tools: %s", c.Name, a.toolNames())}
			st.Done[c.ID] = results[i]
			continue
		}
		if t.NeedsApproval != nil && t.NeedsApproval(c.Args) {
			p, ok := st.Pending[c.ID]
			if !ok {
				st.Pending[c.ID] = PendingCall{Call: c, Fingerprint: fingerprint(c.Name, c.Args)}
				waiting = true
				continue
			}
			if p.Decision == nil {
				waiting = true
				continue
			}
			if p.Fingerprint != fingerprint(c.Name, c.Args) { // 状态被改过
				return false, fmt.Errorf("call %q arguments changed after approval was requested", c.ID)
			}
			if !p.Decision.Approved {
				reason := p.Decision.Reason
				if reason == "" {
					reason = "no reason given"
				}
				results[i] = ToolResult{CallID: c.ID, Name: c.Name, IsError: true, Content: "not approved: " + reason}
				st.Done[c.ID] = results[i]
				continue
			}
		}
		toRun = append(toRun, i)
	}

	// 不需要审批的、已批准的，现在就执行；结果写进 Done，之后的恢复不会再执行一遍。
	a.execute(ctx, msg.ToolCalls, toRun, results)
	for _, i := range toRun {
		st.Done[msg.ToolCalls[i].ID] = results[i]
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if waiting {
		return true, nil
	}

	for _, c := range msg.ToolCalls {
		delete(st.Pending, c.ID)
	}
	st.Messages = append(st.Messages, Message{Role: RoleTool, ToolResults: results})
	a.emit(StepEvent{Step: st.Steps, Message: msg, Results: results, Retries: retries})
	return false, nil
}

// execute 并发执行 idx 指定的调用，结果按原顺序写回 results。
func (a *Agent) execute(ctx context.Context, calls []ToolCall, idx []int, results []ToolResult) {
	limit := a.Concurrency
	if limit <= 0 {
		limit = len(idx)
	}
	sem := make(chan struct{}, max(limit, 1))
	var wg sync.WaitGroup
	for _, i := range idx {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = a.runOne(ctx, calls[i])
		}(i)
	}
	wg.Wait()
}

func (a *Agent) runOne(ctx context.Context, c ToolCall) (res ToolResult) {
	res = ToolResult{CallID: c.ID, Name: c.Name}
	t, _ := a.tool(c.Name)
	if a.ToolTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, a.ToolTimeout)
		defer cancel()
	}
	defer func() {
		if p := recover(); p != nil { // 一个工具 panic 不能拖垮整个服务
			res.IsError, res.Content = true, fmt.Sprintf("tool panicked: %v", p)
		}
	}()
	args := c.Args
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	out, err := t.Run(ctx, args)
	if err != nil {
		res.IsError = true
		if errors.Is(err, context.DeadlineExceeded) {
			res.Content = fmt.Sprintf("tool timed out after %s", a.ToolTimeout)
		} else {
			res.Content = err.Error()
		}
		return res
	}
	res.Content = out
	return res
}
