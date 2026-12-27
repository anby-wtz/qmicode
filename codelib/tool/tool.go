package tool

import (
	"context"
)

type Tool interface {
	CallPreMsgFunc(map[string]any) (string, error)
	// CallExecFunc 执行工具。ctx 被取消表示用户中断
	// 返回值：返回值1：工具执行结果（for LLM），返回值2：工具执行结果（for 人类），返回值3：错误对象
	CallExecFunc(ctx context.Context, args map[string]any) (string, string, error)

	GetName() string
	GetDescription() string
	GetParameters() map[string]any
}
