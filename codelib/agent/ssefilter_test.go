package agent

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/openai/openai-go"
	"github.com/openai/openai-go/packages/ssestream"
)

// fakeRoundTripper 直接返回给定 body 的响应，且不做任何网络访问。
type fakeRoundTripper struct {
	contentType string
	body        string
}

func (f fakeRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	res := &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{f.contentType}},
		Body:       io.NopCloser(strings.NewReader(f.body)),
		Request:    req,
	}
	return res, nil
}

func readAll(t *testing.T, body io.Reader, chunk int) string {
	t.Helper()
	var sb strings.Builder
	buf := make([]byte, chunk)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			sb.Write(buf[:n])
		}
		if err == io.EOF {
			return sb.String()
		}
		if err != nil {
			t.Fatalf("read error: %v", err)
		}
	}
}

// TestSSEFilterTransport 校验事件块级过滤：无 data（注释 / retry / 空行 / 空 data）
// 的事件块整块丢弃，带 data 的事件块（含其结尾空行）原样放行。
func TestSSEFilterTransport(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "strata keep-alive 后跟数据块",
			body: ": keep-alive\n\ndata: {\"value\":\"hi\"}\n\ndata: [DONE]\n\n",
			want: "data: {\"value\":\"hi\"}\n\ndata: [DONE]\n\n",
		},
		{
			name: "retry 指令块",
			body: "retry: 3000\n\ndata: {\"value\":\"hi\"}\n\n",
			want: "data: {\"value\":\"hi\"}\n\n",
		},
		{
			name: "CRLF 注释块归一化为 LF",
			body: ": keep-alive\r\n\r\ndata: {\"value\":\"hi\"}\r\n\r\n",
			want: "data: {\"value\":\"hi\"}\n\n",
		},
		{
			name: "多个空事件夹杂",
			body: "data: {\"value\":\"a\"}\n\n: keep-alive\n\nretry: 3000\n\ndata: {\"value\":\"b\"}\n\ndata: [DONE]\n\n",
			want: "data: {\"value\":\"a\"}\n\ndata: {\"value\":\"b\"}\n\ndata: [DONE]\n\n",
		},
		{
			name: "全是空事件",
			body: ": keep-alive\n\nretry: 3000\n\n",
			want: "",
		},
		{
			name: "空 data 不算数据",
			body: "data\n\ndata:\n\ndata:   \n\n",
			want: "",
		},
		{
			name: "event 字段随数据块保留",
			body: "event: message\ndata: {\"value\":\"a\"}\n\n",
			want: "event: message\ndata: {\"value\":\"a\"}\n\n",
		},
		{
			name: "跨行 data 保留",
			body: "data: {\"value\":\ndata: \"a\"}\n\n",
			want: "data: {\"value\":\ndata: \"a\"}\n\n",
		},
		{
			name: "流尾未结束的块丢弃",
			body: "data: {\"value\":\"a\"}\n\ndata: {\"value\":\"b\"}",
			want: "data: {\"value\":\"a\"}\n\n",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := sseFilterTransport{base: fakeRoundTripper{contentType: "text/event-stream", body: c.body}}
			req, _ := http.NewRequest(http.MethodPost, "http://example.invalid/v1/chat/completions", nil)
			res, err := tr.RoundTrip(req)
			if err != nil {
				t.Fatalf("RoundTrip error: %v", err)
			}
			defer res.Body.Close()

			// 一次读 1 字节，覆盖增量读取路径。
			if got := readAll(t, res.Body, 1); got != c.want {
				t.Errorf("filtered body mismatch\n got: %q\nwant: %q", got, c.want)
			}
		})
	}
}

// TestSSEFilterTransportNonSSE 非事件流响应不应被包装。
func TestSSEFilterTransportNonSSE(t *testing.T) {
	body := ": not an sse stream\n\n{\"error\":{\"message\":\"x\"}}"
	tr := sseFilterTransport{base: fakeRoundTripper{contentType: "application/json", body: body}}
	req, _ := http.NewRequest(http.MethodPost, "http://example.invalid/v1/chat/completions", nil)
	res, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip error: %v", err)
	}
	defer res.Body.Close()
	if got := readAll(t, res.Body, 64); got != body {
		t.Errorf("non-sse body changed: %q", got)
	}
}

// TestSSEFilterWithDecoder 过滤后的响应交给 openai-go 的 ssestream 解码器：
// 注释块不再产生 "unexpected end of JSON input"，数据块照常解析。
func TestSSEFilterWithDecoder(t *testing.T) {
	body := ": keep-alive\n\n" +
		"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"he\"}}]}\n\n" +
		": keep-alive\n\n" +
		"retry: 3000\n\n" +
		"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"llo\"}}]}\n\n" +
		"data: [DONE]\n\n"

	tr := sseFilterTransport{base: fakeRoundTripper{contentType: "text/event-stream; charset=utf-8", body: body}}
	req, _ := http.NewRequest(http.MethodPost, "http://example.invalid/v1/chat/completions", nil)
	res, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip error: %v", err)
	}
	defer res.Body.Close()

	stream := ssestream.NewStream[openai.ChatCompletionChunk](ssestream.NewDecoder(res), nil)
	var text strings.Builder
	n := 0
	for stream.Next() {
		n++
		if ch := stream.Current().Choices; len(ch) > 0 {
			text.WriteString(ch[0].Delta.Content)
		}
	}
	if err := stream.Err(); err != nil {
		t.Fatalf("stream error: %v", err)
	}
	if n != 2 || text.String() != "hello" {
		t.Errorf("got %d chunks, text %q; want 2 chunks, \"hello\"", n, text.String())
	}
}

// TestSSEFilterRawUnmarshalsEmptyEvent 反向验证：不过滤时同样的流会让解码器报错，
// 说明过滤层正是修复点（若上游某天修好了解码器，这个测试会失败，可据此移除过滤层）。
func TestSSEFilterRawUnmarshalsEmptyEvent(t *testing.T) {
	body := ": keep-alive\n\ndata: {\"id\":\"c1\",\"choices\":[]}\n\n"
	res := &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
	stream := ssestream.NewStream[openai.ChatCompletionChunk](ssestream.NewDecoder(res), nil)
	for stream.Next() {
	}
	if err := stream.Err(); err == nil || !strings.Contains(err.Error(), "unexpected end of JSON input") {
		t.Fatalf("expected the SDK decoder to fail on a comment-only event, got %v", err)
	}
}
