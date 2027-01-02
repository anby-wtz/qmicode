package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"qmicode-go/codelib"
	"qmicode-go/codelib/modelconfig"
	"qmicode-go/codelib/session"
	"qmicode-go/codelib/tool"
	"time"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/option"
	"github.com/openai/openai-go/packages/param"
	"github.com/openai/openai-go/shared"
)

type OpenAIRuntime struct{}

// 检查接口实现
var _ AgentRuntime = (*OpenAIRuntime)(nil)

// streamHTTPClient 是所有流式请求共用的 HTTP 客户端（http.Client 并发安全）。
// 挂上 sseFilterTransport：滤掉 SSE 注释与无 data 的事件块，避免 openai-go v1
// 的解码器对空 data 做 json.Unmarshal 报 "unexpected end of JSON input"。
// 不设置 Timeout：流式回答可能持续很久，与 http.DefaultClient 行为保持一致。
var streamHTTPClient = &http.Client{Transport: sseFilterTransport{}}

func newClient(config modelconfig.ModelConfig) openai.Client {
	return openai.NewClient(
		option.WithBaseURL(config.BaseURL),
		option.WithAPIKey(config.ApiKey),
		option.WithHeader("User-Agent", fmt.Sprintf("QmiCode/%s (+%s)", codelib.Version, codelib.Github)),
		option.WithHTTPClient(streamHTTPClient),
	)
}

// collectStream 消费一次流式补全：分发 chunk（reasoning / answer）、累积结果，
// 并返回最终的 message、stat 与 usage。Request 和 Compact 共用此逻辑。
func (r *OpenAIRuntime) collectStream(
	client openai.Client,
	ctx context.Context,
	config modelconfig.ModelConfig,
	messages []openai.ChatCompletionMessageParamUnion,
	tools []openai.ChatCompletionToolParam,
	result ChunkResultFuncCallback,
) (*openai.ChatCompletionMessage, *session.LLMMessageStatistics, int, error) {
	params := openai.ChatCompletionNewParams{
		Model:    config.Model,
		Messages: messages,
		Tools:    tools,
		StreamOptions: openai.ChatCompletionStreamOptionsParam{
			IncludeUsage: param.Opt[bool]{Value: true},
		},
	}

	if config.Options.ReasoningEffort != "" { // string的零值是""
		params.ReasoningEffort = shared.ReasoningEffort(config.Options.ReasoningEffort)
	}

	if config.Options.ExtraBody != nil {
		params.SetExtraFields(config.Options.ExtraBody)
	}

	stream := client.Chat.Completions.NewStreaming(ctx, params)

	var acc openai.ChatCompletionAccumulator
	for stream.Next() {
		chunk := stream.Current()
		acc.AddChunk(chunk)

		for _, choice := range chunk.Choices {
			raw := choice.Delta.RawJSON()
			var rawMap map[string]string
			if err := json.Unmarshal([]byte(raw), &rawMap); err != nil {
				continue
			}
			reasoning, ok := rawMap["reasoning"]
			if ok && reasoning != "" {
				result(reasoning, ContentReasoning)
			}
			reasoning, ok = rawMap["reasoning_content"]
			if ok && reasoning != "" {
				result(reasoning, ContentReasoning)
				continue
			}

			if choice.Delta.Content != "" {
				result(choice.Delta.Content, ContentAnswer)
			}
		}
	}

	if ctx.Err() != nil {
		return nil, &session.LLMMessageStatistics{}, 0, ErrInterrupted
	}
	if err := stream.Err(); err != nil {
		return nil, &session.LLMMessageStatistics{}, 0, err
	}

	msg := acc.Choices[0].Message
	usage := int(acc.Usage.TotalTokens)
	inputToken := int(acc.Usage.PromptTokens)
	outputToken := int(acc.Usage.CompletionTokens)
	// 处理缓存输入
	cacheToken := int(acc.Usage.PromptTokensDetails.CachedTokens)
	inputToken -= cacheToken
	return &msg, &session.LLMMessageStatistics{
		CachedInput: cacheToken,
		Input:       inputToken,
		Output:      outputToken,
		ModelId:     config.Model,
		Time:        time.Now().Unix(),
	}, usage, nil
}

func (r *OpenAIRuntime) buildTools(ag Agent) []openai.ChatCompletionToolParam {
	openaiTools := make([]openai.ChatCompletionToolParam, 0)
	for _, t := range ag.ListTools() {
		openaiTools = append(openaiTools, openai.ChatCompletionToolParam{
			Type: "function",
			Function: openai.FunctionDefinitionParam{
				Name:        t.GetName(),
				Description: openai.String(t.GetDescription()),
				Parameters:  t.GetParameters(),
			},
		})
	}
	return openaiTools
}

func openai2toolcall(ts []openai.ChatCompletionMessageToolCall) []session.LLMToolCall {
	tcs := make([]session.LLMToolCall, len(ts))
	for i, t := range ts {
		tcs[i] = session.LLMToolCall{
			ID: t.ID,
			Funtion: session.LLMToolCallFunction{
				Name:      t.Function.Name,
				Arguments: t.Function.Arguments,
			},
		}
	}
	return tcs
}

func (r *OpenAIRuntime) Request(ctx context.Context, ag Agent, config modelconfig.ModelConfig, sess *session.LLMSession, result ChunkResultFuncCallback) ([]ToolCall, error) {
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

	msgRaw, err := sess.GetOpenAIMessages()
	if err != nil {
		return nil, err
	}
	msg, stat, usage, err := r.collectStream(client, ctx, config, msgRaw, r.buildTools(ag), result)
	if err != nil {
		if errors.Is(err, ErrInterrupted) && (partialContent != "" || reasoning != "") {
			// 用户中断：保留已产出的部分输出为一条 assistant message（不保存未完成的 tool_calls，避免产生非法会话）
			sess.AddMessage(session.NewAssistantMessage(partialContent, &reasoning, []session.LLMToolCall{},
				&session.LLMMessageStatistics{
					Output:  outputCount,
					ModelId: config.Model,
					Time:    time.Now().Unix(),
				}))
		}
		return nil, err
	}

	sess.AddMessage(session.NewAssistantMessage(msg.Content, &reasoning, openai2toolcall(msg.ToolCalls), stat))

	if len(msg.ToolCalls) > 0 {
		return msg.ToolCalls, nil
	}

	sess.Usage = usage

	return nil, nil
}

func (r *OpenAIRuntime) ExecuteTools(ctx context.Context, ag Agent, ts []ToolCall, sess *session.LLMSession, premsgfunc PreMsgFilterFuncCallback, aftermsgfunc AfterMsgFuncCallback) error {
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
		var tmp *session.LLMMessage
		if len(res.Images) > 0 {
			t := "Current Runtime Does NOT Support Image Result"
			human = "Current Runtime Does NOT Support Image Result"
			r, _ := session.NewToolCallMessage(tc.ID, tool.ToolResult{
				Text: &t,
			})
			sess.AddMessage(r)
			aftermsgfunc(human, errors.New(t))
			goto Skip
		}
		if err != nil {
			t := fmt.Sprintf("Error: %v", err)
			r, _ := session.NewToolCallMessage(tc.ID, tool.ToolResult{
				Text: &t,
			})
			sess.AddMessage(r)
			goto Skip
		}
		tmp, _ = session.NewToolCallMessage(tc.ID, res)
		sess.AddMessage(tmp)
	Skip:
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

func (r *OpenAIRuntime) Compact(ctx context.Context, ag Agent, config modelconfig.ModelConfig, sess *session.LLMSession, result ChunkResultFuncCallback) error {
	if ctx == nil {
		ctx = context.Background()
	}
	client := newClient(config)
	msgstr, err := sess.GetMessageString()
	if err != nil {
		return err
	}

	msg, _, _, err := r.collectStream(client, ctx, config, []openai.ChatCompletionMessageParamUnion{
		openai.SystemMessage(ag.GetCompactPrompt()),
		openai.UserMessage(msgstr),
	}, nil, result)
	if err != nil {
		// 用户中断直接返回
		return err
	}

	sess.AddCompactMessage(msg.Content)

	return nil
}
