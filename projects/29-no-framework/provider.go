package noframework

import "encoding/json"

// 这个文件是“框架替你做的第一件事”：把同一份对话翻译成各家 API 的请求格式。
// 只写编码方向，够看出差别在哪。真实项目里还要写响应解码、流式分片的拼接、错误码到 RetryableError 的映射。

// AnthropicBody 生成 Messages API 的请求体（不含 model、max_tokens 等参数）。
// 差别：system 在顶层；工具结果放在 role=user 的消息里，用 tool_use_id 对应；参数是对象不是字符串。
func AnthropicBody(req Request) map[string]any {
	var msgs []map[string]any
	for _, m := range req.Messages {
		switch m.Role {
		case RoleUser:
			msgs = append(msgs, map[string]any{"role": "user", "content": m.Text})
		case RoleAssistant:
			var content []map[string]any
			if m.Text != "" {
				content = append(content, map[string]any{"type": "text", "text": m.Text})
			}
			for _, c := range m.ToolCalls {
				content = append(content, map[string]any{"type": "tool_use", "id": c.ID, "name": c.Name, "input": json.RawMessage(c.Args)})
			}
			msgs = append(msgs, map[string]any{"role": "assistant", "content": content})
		case RoleTool:
			var content []map[string]any
			for _, r := range m.ToolResults {
				block := map[string]any{"type": "tool_result", "tool_use_id": r.CallID, "content": r.Content}
				if r.IsError {
					block["is_error"] = true
				}
				content = append(content, block)
			}
			msgs = append(msgs, map[string]any{"role": "user", "content": content})
		}
	}
	tools := make([]map[string]any, len(req.Tools))
	for i, t := range req.Tools {
		tools[i] = map[string]any{"name": t.Name, "description": t.Description, "input_schema": t.Schema}
	}
	body := map[string]any{"messages": msgs, "tools": tools}
	if req.System != "" {
		body["system"] = req.System
	}
	return body
}

// OpenAIResponsesBody 生成 Responses API 的请求体。
// 差别：指令叫 instructions；对话是 item 列表，工具调用和结果都是独立的 item，用 call_id 对应；
// 参数是 JSON 字符串；没有 is_error 字段，错误只能写进 output 文字里。
func OpenAIResponsesBody(req Request) map[string]any {
	var input []map[string]any
	for _, m := range req.Messages {
		switch m.Role {
		case RoleUser:
			input = append(input, map[string]any{"role": "user", "content": m.Text})
		case RoleAssistant:
			if m.Text != "" {
				input = append(input, map[string]any{"role": "assistant", "content": m.Text})
			}
			for _, c := range m.ToolCalls {
				input = append(input, map[string]any{"type": "function_call", "call_id": c.ID, "name": c.Name, "arguments": string(c.Args)})
			}
		case RoleTool:
			for _, r := range m.ToolResults {
				out := r.Content
				if r.IsError {
					out = "ERROR: " + out
				}
				input = append(input, map[string]any{"type": "function_call_output", "call_id": r.CallID, "output": out})
			}
		}
	}
	tools := make([]map[string]any, len(req.Tools))
	for i, t := range req.Tools {
		tools[i] = map[string]any{"type": "function", "name": t.Name, "description": t.Description, "parameters": t.Schema}
	}
	body := map[string]any{"input": input, "tools": tools}
	if req.System != "" {
		body["instructions"] = req.System
	}
	return body
}
