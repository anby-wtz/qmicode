package session

import (
	"fmt"
	"strings"

	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/responses"
)

// GetResponsesInput 把会话消息列表转换为 Responses API 的输入列表，
// 供 Responses 协议的 Runtime 发起请求。
// 系统提示词不在其中，由请求的 Instructions 参数承载。
func (sess *LLMSession) GetResponsesInput() (responses.ResponseInputParam, error) {
	msgs := sess.GetMessageList()
	res := make(responses.ResponseInputParam, 0, len(msgs))

	// 处理压缩：与 GetOpenAIMessages 一致，用一问一答表示被压缩的历史
	if len(msgs) > 0 && msgs[0].Type == LLMMessageTypeCompact {
		if msgs[0].Content == nil || msgs[0].Content.Text == nil {
			return nil, fmt.Errorf("compact content is nil")
		}
		res = append(res, responses.ResponseInputItemUnionParam{
			OfInputMessage: &responses.ResponseInputItemMessageParam{
				Role: "user",
				Content: responses.ResponseInputMessageContentListParam{
					{OfInputText: &responses.ResponseInputTextParam{Text: "What did we do so far?"}},
				},
			},
		})
		res = append(res, assistantOutputMessage(*msgs[0].Content.Text))
	}

	for _, msg := range msgs {
		if msg.Type != LLMMessageTypeSession {
			continue
		}
		content := msg.Content
		if content == nil {
			return nil, fmt.Errorf("message content is nil")
		}
		switch msg.Role {
		case "user":
			res = append(res, userMessage(content))
		case "assistant":
			if content.Reasoning != nil && *content.Reasoning != "" {
				res = append(res, reasoningItem(*content.Reasoning))
			}
			if content.Text != nil && *content.Text != "" {
				res = append(res, assistantOutputMessage(*content.Text))
			}
			for _, tc := range content.ToolCalls {
				res = append(res, responses.ResponseInputItemUnionParam{
					OfFunctionCall: &responses.ResponseFunctionToolCallParam{
						CallID:    tc.ID,
						Name:      tc.Funtion.Name,
						Arguments: tc.Funtion.Arguments,
					},
				})
			}
		case "tool":
			if content.ToolCallID != nil {
				res = append(res, functionCallOutput(*content.ToolCallID, content))
			}
		}
	}
	return res, nil
}

// userMessage 把 user 消息转换为输入消息条目：文本用 input_text，
// 图片用 mediaContent 转换为 input_image 或 input_file。
func userMessage(content *LLMMessageContent) responses.ResponseInputItemUnionParam {
	parts := make(responses.ResponseInputMessageContentListParam, 0)
	if content.Text != nil && *content.Text != "" {
		parts = append(parts, responses.ResponseInputContentUnionParam{
			OfInputText: &responses.ResponseInputTextParam{Text: *content.Text},
		})
	}
	for _, part := range content.ContentParts {
		if part == nil || part.OfImageURL == nil {
			continue
		}
		parts = append(parts, mediaContent(*part.OfImageURL))
	}
	return responses.ResponseInputItemUnionParam{
		OfInputMessage: &responses.ResponseInputItemMessageParam{
			Role:    "user",
			Content: parts,
		},
	}
}

// assistantOutputMessage 把一段文本转换为 assistant 输出消息条目，
// 用于回传 assistant 正文与压缩摘要。
func assistantOutputMessage(text string) responses.ResponseInputItemUnionParam {
	return responses.ResponseInputItemUnionParam{
		OfOutputMessage: &responses.ResponseOutputMessageParam{
			Content: []responses.ResponseOutputMessageContentUnionParam{
				{OfOutputText: &responses.ResponseOutputTextParam{Text: text}},
			},
		},
	}
}

// reasoningItem 把会话中保存的推理文本转换为 reasoning 输入条目，随历史回传。
// 目标协议的 reasoning 条目在 content 字段携带 reasoning_text 部件，
// 没有 id 字段，也不接受 summary 与 encrypted_content，
// 服务端会把纯文本 content 合并进相邻的 assistant 消息。
// openai-go 的 ResponseReasoningItemParam 没有 Content 字段，
// 且 id、summary 字段与协议不符，因此用 SetExtraFields 注入 content 并用 Omit 去掉 id。
func reasoningItem(text string) responses.ResponseInputItemUnionParam {
	item := responses.ResponseReasoningItemParam{}
	item.SetExtraFields(map[string]any{
		"content": []map[string]any{
			{"type": "reasoning_text", "text": text},
		},
		"id": param.Omit,
	})
	return responses.ResponseInputItemUnionParam{OfReasoning: &item}
}

// mediaContent 把会话中存储的图片地址转换为输入内容部件：
// pdf 的 data URL 按 input_file 回传，其余按 input_image 回传。
// image_url 与 file_data 都接受 base64 data URL 与完整 URL。
func mediaContent(url string) responses.ResponseInputContentUnionParam {
	if strings.HasPrefix(url, "data:application/pdf") {
		return responses.ResponseInputContentUnionParam{
			OfInputFile: &responses.ResponseInputFileParam{
				FileData: param.Opt[string]{Value: url},
			},
		}
	}
	return responses.ResponseInputContentUnionParam{
		OfInputImage: &responses.ResponseInputImageParam{
			ImageURL: param.Opt[string]{Value: url},
		},
	}
}

// functionCallOutput 把 tool 消息转换为 function_call_output 条目。
// 结果带图片时，output 字段要写成 input_text 与 input_image / input_file
// 混合的部件列表；openai-go v1.12.0 的类型定义中 Output 只有字符串，
// 因此用 SetExtraFields 以相同的键覆盖 output 字段。
func functionCallOutput(callID string, content *LLMMessageContent) responses.ResponseInputItemUnionParam {
	text := ""
	if content.Text != nil {
		text = *content.Text
	}
	item := responses.ResponseInputItemFunctionCallOutputParam{
		CallID: callID,
		Output: text,
	}
	if len(content.ContentParts) > 0 {
		parts := make(responses.ResponseInputMessageContentListParam, 0, len(content.ContentParts)+1)
		if text != "" {
			parts = append(parts, responses.ResponseInputContentUnionParam{
				OfInputText: &responses.ResponseInputTextParam{Text: text},
			})
		}
		for _, part := range content.ContentParts {
			if part == nil || part.OfImageURL == nil {
				continue
			}
			parts = append(parts, mediaContent(*part.OfImageURL))
		}
		item.SetExtraFields(map[string]any{"output": parts})
	}
	return responses.ResponseInputItemUnionParam{OfFunctionCallOutput: &item}
}
