package noframework

import (
	"encoding/json"
	"fmt"
)

// State 是一次运行的全部状态，可以直接 json.Marshal 存进数据库，也可以交给另一台机器继续跑。
// 它就是 4.5 课里 AI SDK 的“消息历史”、OpenAI 的 RunState、Mastra 的快照，只不过格式由你定。
type State struct {
	Messages []Message `json:"messages"`
	Steps    int       `json:"steps"`
	Usage    Usage     `json:"usage"`
	// Pending 是等人审批的调用，按调用 ID 索引。
	Pending map[string]PendingCall `json:"pending,omitempty"`
	// Done 记录已经执行过的调用结果。恢复时先查这里，保证同一个调用最多执行一次。
	Done map[string]ToolResult `json:"done,omitempty"`
}

type PendingCall struct {
	Call        ToolCall `json:"call"`
	Fingerprint string   `json:"fingerprint"`
	// Decision 为 nil 表示还没决定。
	Decision *Decision `json:"decision,omitempty"`
}

type Decision struct {
	Approved bool   `json:"approved"`
	Reason   string `json:"reason,omitempty"`
}

func NewState(prompt string) *State {
	return &State{Messages: []Message{{Role: RoleUser, Text: prompt}}}
}

func (s *State) Marshal() ([]byte, error) { return json.Marshal(s) }

func UnmarshalState(b []byte) (*State, error) {
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Decide 记录人的决定。fp 必须和审批界面展示时的指纹一致：参数被改过就拒绝，
// 这就是 4.5 课 AI SDK 的 experimental_toolApprovalSecret 要解决的问题。
// 这里状态存在服务端，指纹只防“审批界面展示的和要执行的不是同一组参数”。
func (s *State) Decide(callID, fp string, d Decision) error {
	p, ok := s.Pending[callID]
	if !ok {
		return fmt.Errorf("no pending call %q", callID)
	}
	if p.Fingerprint != fp {
		return fmt.Errorf("fingerprint mismatch for %q: approval was for different arguments", callID)
	}
	p.Decision = &d
	s.Pending[callID] = p
	return nil
}

// Undecided 返回还没有决定的审批，按调用 ID 排列由调用方自己处理。
func (s *State) Undecided() []PendingCall {
	var out []PendingCall
	for _, m := range s.Messages {
		for _, c := range m.ToolCalls {
			if p, ok := s.Pending[c.ID]; ok && p.Decision == nil {
				out = append(out, p)
			}
		}
	}
	return out
}
