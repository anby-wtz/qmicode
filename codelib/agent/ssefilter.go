package agent

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
)

// sseFilterTransport 是给 openai-go v1 用的 http.RoundTripper。
//
// openai-go v1 的 SSE 解码器（packages/ssestream）在遇到空行时无条件派发一个
// 事件，随后对事件数据直接 json.Unmarshal；而 SSE 规范允许注释行（": ..."）、
// "retry:" 指令等不含 data 字段的事件块。这类块派发出的 data 是空的，
// json.Unmarshal 于是报 "unexpected end of JSON input"，整条流随之失败。
// 本机 Strata 在预填充/心跳期间会发 ": keep-alive"，必然触发该问题。
//
// 这里在 HTTP 层做一个流式过滤器：按事件块（以空行结束）为单位，只有块内存在
// 带非空值的 data 字段时才原样放行，其余整块丢弃。SSE 规范里注释与无 data 的
// 事件本就应当被客户端忽略，因此过滤不改变语义；SDK 的解码器无需改动。
type sseFilterTransport struct {
	base http.RoundTripper // 为 nil 时使用 http.DefaultTransport
}

func (t sseFilterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	res, err := base.RoundTrip(req)
	if err != nil || res == nil || res.Body == nil {
		return res, err
	}
	// 只有事件流需要过滤；JSON 错误体等其它响应原样返回。
	mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if mt != "text/event-stream" {
		return res, nil
	}
	res.Body = newSSEFilterBody(res.Body)
	return res, nil
}

// sseFilterBody 逐事件块过滤 SSE 响应体，读取方式保持流式（不整包缓冲）。
type sseFilterBody struct {
	src io.ReadCloser
	br  *bufio.Reader
	out []byte // 已过滤、等待被读走的字节
	err error  // 底层错误的暂存，等 out 读空后返回一次
	// done 表示底层流已结束（正常或出错）
	done bool
	// block 是正在收集的事件块；hasData 表示块内已有带非空值的 data 字段
	block   []byte
	hasData bool
}

func newSSEFilterBody(rc io.ReadCloser) io.ReadCloser {
	return &sseFilterBody{src: rc, br: bufio.NewReaderSize(rc, 64*1024)}
}

func (b *sseFilterBody) Read(p []byte) (int, error) {
	for len(b.out) == 0 {
		if b.done {
			if b.err != nil {
				err := b.err
				b.err = nil
				return 0, err
			}
			return 0, io.EOF
		}
		b.fill()
	}
	n := copy(p, b.out)
	b.out = b.out[n:]
	return n, nil
}

func (b *sseFilterBody) Close() error { return b.src.Close() }

// fill 从底层读取行，直到攒出一个可以放行的事件块（或读到流尾）。
// 只要 out 里有内容就返回，保证逐事件增量输出、不额外缓冲整个响应。
func (b *sseFilterBody) fill() {
	for {
		line, err := b.br.ReadBytes('\n')
		if len(line) > 0 {
			line = bytes.TrimRight(line, "\r\n") // CRLF 归一化为 LF
			if len(line) == 0 {
				// 空行：事件块结束。只有带数据的块才放行（含其结尾空行）。
				if b.hasData {
					b.out = append(b.out, b.block...)
					b.out = append(b.out, '\n')
				}
				b.block = b.block[:0]
				b.hasData = false
			} else {
				if sseLineHasData(line) {
					b.hasData = true
				}
				b.block = append(b.block, line...)
				b.block = append(b.block, '\n')
			}
		}
		if err != nil {
			// 流尾：没等到结尾空行的残块，下游解码器本来也不会派发，直接丢弃。
			b.block = b.block[:0]
			b.hasData = false
			b.done = true
			if !errors.Is(err, io.EOF) {
				b.err = err
			}
			return
		}
		if len(b.out) > 0 {
			return
		}
	}
}

// sseLineHasData 判断该行是否为带非空值的 SSE data 字段。
// "data"（无冒号）或 "data:" 只贡献空负载，下游对 "\n" 做 json.Unmarshal 一样会报错，
// 所以不算有效的 data。
func sseLineHasData(line []byte) bool {
	if !bytes.HasPrefix(line, []byte("data")) {
		return false
	}
	rest := line[len("data"):]
	if len(rest) == 0 || rest[0] != ':' {
		return false
	}
	return len(bytes.TrimSpace(rest[1:])) > 0
}
