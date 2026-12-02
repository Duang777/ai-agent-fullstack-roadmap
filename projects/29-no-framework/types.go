// Package noframework 是一个不依赖任何 agent 框架的工具循环：
// 只用标准库，把 4.1–4.5 课里框架替你做的事情逐项写出来。
package noframework

import (
	"context"
	"encoding/json"
)

// Role 是消息的角色。和各家 API 的映射在 provider 适配层做，循环本身不关心。
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type ToolCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type ToolResult struct {
	CallID  string `json:"call_id"`
	Name    string `json:"name"`
	Content string `json:"content"`
	IsError bool   `json:"is_error,omitempty"`
}

// Message 只有三种形状：user / assistant 的文字、assistant 的工具调用、tool 的工具结果。
type Message struct {
	Role        Role         `json:"role"`
	Text        string       `json:"text,omitempty"`
	ToolCalls   []ToolCall   `json:"tool_calls,omitempty"`
	ToolResults []ToolResult `json:"tool_results,omitempty"`
}

type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}

type Request struct {
	System   string
	Messages []Message
	Tools    []ToolSpec
}

type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

func (u Usage) Total() int { return u.InputTokens + u.OutputTokens }

type Response struct {
	Message Message
	Usage   Usage
}

// Model 是你和模型供应商之间唯一的接口。真实实现里它包一层官方 SDK（openai-go、anthropic-sdk-go……）。
type Model interface {
	Generate(ctx context.Context, req Request) (Response, error)
}

// Tool 的业务逻辑和任何框架无关；换框架时只需要写一层适配。
type Tool struct {
	Spec ToolSpec
	// Run 拿到的是原始 JSON，自己解码，解码失败返回 *ArgError，循环会把它交给模型。
	Run func(ctx context.Context, args json.RawMessage) (string, error)
	// NeedsApproval 为 nil 表示从不需要审批。
	NeedsApproval func(args json.RawMessage) bool
}

// ArgError 表示参数不合法。和普通错误一样交给模型，但单独一个类型，方便统计“模型传错参数”的频率。
type ArgError struct{ Msg string }

func (e *ArgError) Error() string { return "invalid arguments: " + e.Msg }

// Decode 是工具里最常用的一步：严格解码，多余字段也算错。
func Decode[T any](raw json.RawMessage) (T, error) {
	var v T
	dec := json.NewDecoder(bytesReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return v, &ArgError{Msg: err.Error()}
	}
	return v, nil
}
