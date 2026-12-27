package tool

import (
	"context"
)

// 优先级：Base64 > URL > Path
type ToolImage struct {
	ImagePath   *string `json:"image_path,omitempty"`
	ImageBase64 *string `json:"image_base64,omitempty"`
	ImageURL    *string `json:"image_url,omitempty"`
}

type ToolResult struct {
	Text *string `json:"text"`

	Images []ToolImage `json:"images,omitempty"` // 图片列表

}

type Tool interface {
	CallPreMsgFunc(map[string]any) (string, error)
	// CallExecFunc 执行工具。ctx 被取消表示用户中断
	// 返回值：返回值1：工具执行结果（for LLM），返回值2：工具执行结果（for 人类），返回值3：错误对象
	CallExecFunc(ctx context.Context, args map[string]any) (ToolResult, string, error)

	GetName() string
	GetDescription() string
	GetParameters() map[string]any
}
