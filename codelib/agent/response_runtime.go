package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"qmicode-go/codelib/modelconfig"
	"qmicode-go/codelib/session"
	"qmicode-go/codelib/tool"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/responses"
	"github.com/openai/openai-go/shared"
	"github.com/openai/openai-go/shared/constant"
)

// OpenAIResponsesRuntime 是基于 OpenAI Responses API 的 Runtime 实现，
// 负责 LLM 流式请求、chunk 分发与工具调度。与 OpenAIRuntime 一样是无状态的：
// 提示词与工具一律取自每次调用传入的 Agent，不保存任何引用。
// 与 Chat Completions 实现的差异：工具结果中的图片会写入会话，
// 并在下一轮请求中随 function_call_output 回传给模型。
type OpenAIResponsesRuntime struct{}

// 检查接口实现
var _ AgentRuntime = (*OpenAIResponsesRuntime)(nil)

// NewResponsesRuntime 创建一个基于 OpenAI Responses API 的 Runtime。
// 不接收任何依赖：Agent 与 ModelConfig 均由调用方在每次调用时传入。
func NewResponsesRuntime() *OpenAIResponsesRuntime {
	return &OpenAIResponsesRuntime{}
}

func (r *OpenAIResponsesRuntime) buildTools(ag Agent) []responses.ToolUnionParam {
	openaiTools := make([]responses.ToolUnionParam, 0)
	for _, t := range ag.ListTools() {
		openaiTools = append(openaiTools, responses.ToolUnionParam{
			OfFunction: &responses.FunctionToolParam{
				Name:        t.GetName(),
				Description: openai.String(t.GetDescription()),
				Parameters:  t.GetParameters(),
				Strict:      param.Opt[bool]{Value: false},
			},
		})
	}
	return openaiTools
}

// sess2responsesInput 把会话消息列表转换为 Responses API 的输入列表。
// 系统提示词不在其中，由请求的 Instructions 参数承载。
func sess2responsesInput(sess *session.LLMSession) (responses.ResponseInputParam, error) {
	msgs := sess.GetMessageList()
	res := make(responses.ResponseInputParam, 0, len(msgs))

	// 处理压缩：与 Chat Completions 实现一致，用一问一答表示被压缩的历史
	if len(msgs) > 0 && msgs[0].Type == session.LLMMessageTypeCompact {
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
		if msg.Type != session.LLMMessageTypeSession {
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
			// reasoning 只用于展示，不随历史回传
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
func userMessage(content *session.LLMMessageContent) responses.ResponseInputItemUnionParam {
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
func functionCallOutput(callID string, content *session.LLMMessageContent) responses.ResponseInputItemUnionParam {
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

// responsesError 从 failed / incomplete 的 Response 中提取错误信息。
func responsesError(resp responses.Response) error {
	if resp.Error.Message != "" {
		return fmt.Errorf("responses: %s (%v)", resp.Error.Message, resp.Error.Code)
	}
	if resp.IncompleteDetails.Reason != "" {
		return fmt.Errorf("responses: incomplete: %s", resp.IncompleteDetails.Reason)
	}
	return errors.New("responses: request failed")
}

// collectResponseStream 消费一次流式响应：分发 chunk（reasoning / answer），
// 并返回最终的 Response。Request 和 Compact 共用此逻辑。
func (r *OpenAIResponsesRuntime) collectResponseStream(
	client openai.Client,
	ctx context.Context,
	config modelconfig.ModelConfig,
	instructions string,
	input responses.ResponseInputParam,
	tools []responses.ToolUnionParam,
	result ChunkResultFuncCallback,
) (*responses.Response, error) {
	params := responses.ResponseNewParams{
		Model:        config.Model,
		Instructions: openai.String(instructions),
		Input: responses.ResponseNewParamsInputUnion{
			OfInputItemList: input,
		},
		Tools: tools,
		// Store 关闭：本项目每轮重发完整历史，不依赖服务端状态
		Store: param.Opt[bool]{Value: false},
	}

	if config.Options.ReasoningEffort != "" { // string的零值是""
		params.Reasoning = shared.ReasoningParam{
			Effort: shared.ReasoningEffort(config.Options.ReasoningEffort),
		}
	}

	if config.Options.ExtraBody != nil {
		params.SetExtraFields(config.Options.ExtraBody)
	}

	stream := client.Responses.NewStreaming(ctx, params)

	var final *responses.Response
	for stream.Next() {
		event := stream.Current()
		switch event.Type {
		case "response.output_text.delta":
			// delta 是 union 类型，output_text.delta 事件的 delta 为字符串
			if event.Delta.OfString != "" {
				result(event.Delta.OfString, ContentAnswer)
			}
		case "response.reasoning_summary_text.delta":
			if event.Delta.OfString != "" {
				result(event.Delta.OfString, ContentReasoning)
			}
		case "response.completed":
			resp := event.Response
			final = &resp
		case "response.failed", "response.incomplete":
			return nil, responsesError(event.Response)
		case "error":
			return nil, fmt.Errorf("responses: %s (%s)", event.Message, event.Code)
		}
	}

	if ctx.Err() != nil {
		return nil, ErrInterrupted
	}
	if err := stream.Err(); err != nil {
		return nil, err
	}
	if final == nil {
		return nil, errors.New("responses: stream ended without response.completed")
	}
	return final, nil
}

// extractOutput 从最终 Response 中分离正文、推理文本与函数调用。
func extractOutput(resp *responses.Response) (content string, reasoning string, calls []responses.ResponseFunctionToolCall) {
	for _, item := range resp.Output {
		switch item.Type {
		case "message":
			for _, part := range item.Content {
				content += part.AsOutputText().Text
			}
		case "reasoning":
			for _, summary := range item.Summary {
				reasoning += summary.Text
			}
		case "function_call":
			calls = append(calls, item.AsFunctionCall())
		}
	}
	return
}

// responses2toolcall 把 Responses 的函数调用条目转为本包使用的 ToolCall 类型。
// ID 填 CallID，保证 ExecuteTools 写入的 tool 消息的 ToolCallID
// 在下一轮请求中能对上 function_call_output 的 call_id。
func responses2toolcall(calls []responses.ResponseFunctionToolCall) []ToolCall {
	tcs := make([]ToolCall, len(calls))
	for i, c := range calls {
		tcs[i] = openai.ChatCompletionMessageToolCall{
			ID:   c.CallID,
			Type: constant.Function("function"),
			Function: openai.ChatCompletionMessageToolCallFunction{
				Name:      c.Name,
				Arguments: c.Arguments,
			},
		}
	}
	return tcs
}

func (r *OpenAIResponsesRuntime) Request(ctx context.Context, ag Agent, config modelconfig.ModelConfig, sess *session.LLMSession, result ChunkResultFuncCallback) ([]ToolCall, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	client := newClient(config)
	var partialContent string // 已产出的正文内容，用于中断时保留为 assistant message
	var reasoning string

	prevCallback := result
	result = func(s string, t LLMChunkContentType) {
		switch t {
		case ContentAnswer:
			partialContent += s
			prevCallback(s, ContentAnswer)
			return
		case ContentReasoning:
			reasoning += s
			prevCallback(s, ContentReasoning)
			return
		}
	}

	input, err := sess2responsesInput(sess)
	if err != nil {
		return nil, err
	}

	resp, err := r.collectResponseStream(client, ctx, config, sess.SystemMessage, input, r.buildTools(ag), result)
	if err != nil {
		if errors.Is(err, ErrInterrupted) && (partialContent != "" || reasoning != "") {
			// 用户中断：保留已产出的部分输出为一条 assistant message（不保存未完成的 tool_calls，避免产生非法会话）
			sess.AddMessage(session.NewAssistantMessage(partialContent, &reasoning, []session.LLMToolCall{}))
		}
		return nil, err
	}

	// 个别第三方端点的 completed 事件不携带完整 output，回退到流式累积的内容
	content, itemReasoning, calls := extractOutput(resp)
	if content == "" {
		content = partialContent
	}
	if itemReasoning == "" {
		itemReasoning = reasoning
	}

	tcs := responses2toolcall(calls)
	sess.AddMessage(session.NewAssistantMessage(content, &itemReasoning, openai2toolcall(tcs)))

	if len(tcs) > 0 {
		return tcs, nil
	}

	sess.Usage = int(resp.Usage.TotalTokens)

	return nil, nil
}

func (r *OpenAIResponsesRuntime) ExecuteTools(ctx context.Context, ag Agent, ts []ToolCall, sess *session.LLMSession, premsgfunc PreMsgFilterFuncCallback, aftermsgfunc AfterMsgFuncCallback) error {
	if ctx == nil {
		ctx = context.Background()
	}
	interrupted := false
	for _, tc := range ts {
		args := make(map[string]any)
		json.Unmarshal([]byte(tc.Function.Arguments), &args)

		// 已中断：当前及后续工具全部标记为 Aborted，保证 assistant.tool_calls 与 tool message 一一对应。
		if ctx.Err() != nil || interrupted {
			t := "Human Aborted"
			r, _ := session.NewToolCallMessage(tc.ID, tool.ToolResult{
				Text: &t,
			})
			sess.AddMessage(r)
			interrupted = true
			continue
		}

		t, ok := ag.FindTool(tc.Function.Name)
		if !ok {
			t := fmt.Sprintf("Error: tool %s not found", tc.Function.Name)
			r, _ := session.NewToolCallMessage(tc.ID, tool.ToolResult{
				Text: &t,
			})
			sess.AddMessage(r)
			continue
		}

		premsg, err := t.CallPreMsgFunc(args)
		if !premsgfunc(premsg, err) {
			t := "This Tool Call is NOT Allowed"
			r, _ := session.NewToolCallMessage(tc.ID, tool.ToolResult{
				Text: &t,
			})
			sess.AddMessage(r)
			continue
		}

		res, human, err := t.CallExecFunc(ctx, args)
		if err != nil {
			t := fmt.Sprintf("Error: %v", err)
			r, _ := session.NewToolCallMessage(tc.ID, tool.ToolResult{
				Text: &t,
			})
			sess.AddMessage(r)
		} else {
			// 与 Chat Completions 实现不同：图片结果原样写入会话，
			// 下一轮请求随 function_call_output 回传给模型。
			r, rerr := session.NewToolCallMessage(tc.ID, res)
			if rerr != nil {
				t := fmt.Sprintf("Error: %v", rerr)
				r, _ = session.NewToolCallMessage(tc.ID, tool.ToolResult{
					Text: &t,
				})
			}
			sess.AddMessage(r)
		}
		aftermsgfunc(human, err)

		if ctx.Err() != nil {
			interrupted = true // 工具执行期间被中断：剩余工具在下一轮循环标记为 Aborted
		}
	}
	if interrupted {
		return ErrInterrupted
	}
	return nil
}

func (r *OpenAIResponsesRuntime) Compact(ctx context.Context, ag Agent, config modelconfig.ModelConfig, sess *session.LLMSession, result ChunkResultFuncCallback) error {
	if ctx == nil {
		ctx = context.Background()
	}
	client := newClient(config)
	msgstr, err := sess.GetMessageString()
	if err != nil {
		return err
	}

	input := responses.ResponseInputParam{
		{
			OfInputMessage: &responses.ResponseInputItemMessageParam{
				Role: "user",
				Content: responses.ResponseInputMessageContentListParam{
					{OfInputText: &responses.ResponseInputTextParam{Text: msgstr}},
				},
			},
		},
	}

	resp, err := r.collectResponseStream(client, ctx, config, ag.GetCompactPrompt(), input, nil, result)
	if err != nil {
		// 用户中断直接返回
		return err
	}

	content, _, _ := extractOutput(resp)
	sess.AddCompactMessage(content)

	return nil
}
