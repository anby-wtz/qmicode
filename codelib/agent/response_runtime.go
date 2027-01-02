package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			// reasoning_summary_text.delta 是 OpenAI 的思维链摘要事件；
			// reasoning_text.delta 是原始推理文本增量，两者都以字符串形式携带 delta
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
			// For LM Studio and Strata, reasoning写在content里面
			for _, reason := range item.Content {
				if reason.Type == "reasoning_text" {
					reasoning += reason.Text
				}
			}
			// For Moark, reasoning写在summary里面
			if reasoning == "" {
				for _, reason := range item.Summary {
					reasoning += reason.Text
				}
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
	outputCount := 0
	result = func(s string, t LLMChunkContentType) {
		outputCount++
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

	input, err := sess.GetResponsesInput()
	if err != nil {
		return nil, err
	}

	resp, err := r.collectResponseStream(client, ctx, config, sess.SystemMessage, input, r.buildTools(ag), result)
	if err != nil {
		if errors.Is(err, ErrInterrupted) && (partialContent != "" || reasoning != "") {
			// 用户中断：保留已产出的部分输出为一条 assistant message（不保存未完成的 tool_calls，避免产生非法会话）
			sess.AddMessage(session.NewAssistantMessage(partialContent, &reasoning, []session.LLMToolCall{},
				&session.LLMMessageStatistics{
					Output:  outputCount, // 这里只能确定输出token，无法确定输入token
					ModelId: config.Model,
					Time:    time.Now().Unix(),
				}))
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
	usage := resp.Usage
	inputTokens := usage.InputTokens
	outputTokens := usage.OutputTokens
	cacheTokens := usage.InputTokensDetails.CachedTokens
	inputTokens -= cacheTokens // 从输入token中扣除缓存token
	sess.AddMessage(session.NewAssistantMessage(content, &itemReasoning, openai2toolcall(tcs),
		&session.LLMMessageStatistics{
			CachedInput: int(cacheTokens),
			Input:       int(inputTokens),
			Output:      int(outputTokens),
			ModelId:     config.Model,
			Time:        time.Now().Unix(),
		}))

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
