package agent

import (
	"context"

	"qmicode-go/codelib/modelconfig"
	"qmicode-go/codelib/session"
)

// AgentRuntime 执行层：对一次会话进行 LLM 请求与工具调度。
// Runtime 自身完全无状态、不持有资源、无生命周期方法：Agent 与 ModelConfig
// 都在每次调用时传入，因此 Agent、ModelConfig、Runtime 三者严格正交、可任意插拔。
type AgentRuntime interface {
	// Request 发起一次流式对话。ctx 被取消时立即停止，并把已产出的部分输出保留为一条 assistant message（若有任何产出）。
	Request(ctx context.Context, ag Agent, config modelconfig.ModelConfig, sess *session.LLMSession, result ChunkResultFuncCallback) ([]ToolCall, error)
	// ExecuteTools 依次执行工具调用。ctx 被取消时，当前及后续的工具都会被标记为 Aborted（写入对应 tool message），保证会话一致性。
	ExecuteTools(ctx context.Context, ag Agent, tcs []ToolCall, sess *session.LLMSession, premsgfunc PreMsgFilterFuncCallback, aftermsgfunc AfterMsgFuncCallback) error
	// Compact 压缩上下文。ctx 被取消时立即停止，不修改会话状态。
	Compact(ctx context.Context, ag Agent, config modelconfig.ModelConfig, sess *session.LLMSession, result ChunkResultFuncCallback) error
}

type LLMChunkContentType int

const (
	ContentReasoning LLMChunkContentType = iota
	ContentAnswer
)

// NewAgentRuntime 创建一个默认 Runtime，基于 OpenAI Responses API。
// 不接收任何依赖：Agent 与 ModelConfig 均由调用方在每次调用时传入。
func NewAgentRuntime() *OpenAIResponsesRuntime {
	return &OpenAIResponsesRuntime{}
}
