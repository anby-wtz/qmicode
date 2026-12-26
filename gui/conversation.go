package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"qmicode-go/codelib/agent"
	"qmicode-go/gui/controller"

	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"
	"github.com/gotk3/gotk3/pango"
)

// flushInterval 是流式输出批处理间隔。
const flushInterval = 40 * time.Millisecond

// responseView 是当前流式回答的控件集合。
// 正文与思考过程用只读 GtkTextView 承载：流式刷新只向缓冲区末尾追加增量，
// 避免每帧用 SetText 对整段文本做完整重排（GtkLabel 那样会随回答变长越来越卡）。
type responseView struct {
	answer            *gtk.TextView
	answerBuffer      *gtk.TextBuffer
	reasoning         *gtk.TextView
	reasoningBuffer   *gtk.TextBuffer
	expander          *gtk.Expander
	answerText        string
	answerInserted    int
	reasoningInserted int
	// answerPlaceholder 为真表示缓冲区里还是“正在生成…”占位文本，
	// 首个正文分片到达时整体替换它，之后转为增量追加。
	answerPlaceholder bool
}

// newStreamTextView 创建只读、自动换行的流式文本视图。
func newStreamTextView() (*gtk.TextView, *gtk.TextBuffer) {
	view, err := gtk.TextViewNew()
	mustOK(err)
	view.SetWrapMode(gtk.WRAP_WORD_CHAR)
	view.SetEditable(false)
	view.SetCursorVisible(false)
	view.SetAcceptsTab(false)
	view.SetLeftMargin(0)
	view.SetRightMargin(0)
	view.SetTopMargin(0)
	view.SetBottomMargin(0)
	buf, err := view.GetBuffer()
	mustOK(err)
	return view, buf
}

// newWrappedLabel 创建自动换行、可选择的文本标签。
func newWrappedLabel(text string) *gtk.Label {
	label, err := gtk.LabelNew(text)
	mustOK(err)
	label.SetLineWrap(true)
	label.SetLineWrapMode(pango.WRAP_WORD_CHAR)
	label.SetXAlign(0)
	label.SetSelectable(true)
	return label
}

// newHeading 创建粗体标题标签。
func newHeading(text string) *gtk.Label {
	label, err := gtk.LabelNew("")
	mustOK(err)
	label.SetMarkup("<b>" + glib.MarkupEscapeText(text) + "</b>")
	label.SetXAlign(0)
	return label
}

// addUserBubble 以右对齐气泡显示一条用户消息。
func (g *desktopUI) addUserBubble(text string) {
	bubble, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	mustOK(err)
	label := newWrappedLabel(text)
	bubble.PackStart(label, false, false, 0)
	styleClass(bubble, "dsh-bubble")
	row, err := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	mustOK(err)
	row.PackEnd(bubble, true, true, 0)
	g.history.PackStart(row, false, false, 0)
	row.ShowAll()
	g.followOutput()
}

// addAssistantRow 创建一行助手消息容器：左侧头像点 + 右侧内容列。
func (g *desktopUI) addAssistantRow() (*gtk.Box, *gtk.Box) {
	dot, err := gtk.LabelNew("")
	mustOK(err)
	dot.SetMarkup(`<span foreground="#4176e6">●</span>`)
	dot.SetXAlign(0)
	dot.SetYAlign(0)
	dot.SetMarginTop(2)
	content, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 6)
	mustOK(err)
	content.SetHExpand(true)
	row, err := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 10)
	mustOK(err)
	row.PackStart(dot, false, false, 0)
	row.PackStart(content, true, true, 0)
	styleClass(row, "dsh-assistant")
	g.history.PackStart(row, false, false, 0)
	return row, content
}

// addAssistantBlock 以助手样式显示一条历史消息。
func (g *desktopUI) addAssistantBlock(title, text, reasoning string) {
	row, content := g.addAssistantRow()
	header, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	heading := newHeading(title)
	styleClass(heading, "dsh-secondary")
	copyButton, err := gtk.ButtonNewWithLabel(g.tr("复制"))
	mustOK(err)
	styleClass(copyButton, "dsh-ghost")
	styleClass(copyButton, "dsh-copy")
	copyButton.Connect("clicked", func() { g.copyToClipboard(text) })
	header.PackStart(heading, false, false, 0)
	header.PackEnd(copyButton, false, false, 0)
	content.PackStart(header, false, false, 0)
	if reasoning != "" {
		expander, err := gtk.ExpanderNew(g.tr("思考过程"))
		mustOK(err)
		expander.SetExpanded(false)
		expander.Add(newWrappedLabel(reasoning))
		content.PackStart(expander, false, false, 0)
	}
	content.PackStart(newWrappedLabel(text), false, false, 0)
	row.ShowAll()
	g.followOutput()
}

// addToolCard 以圆角卡片显示工具调用或工具结果。
func (g *desktopUI) addToolCard(title, text string) {
	card, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	mustOK(err)
	header, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	heading := newHeading(title)
	styleClass(heading, "dsh-card-title")
	copyButton, err := gtk.ButtonNewWithLabel(g.tr("复制"))
	mustOK(err)
	styleClass(copyButton, "dsh-ghost")
	styleClass(copyButton, "dsh-copy")
	copyButton.Connect("clicked", func() { g.copyToClipboard(text) })
	header.PackStart(heading, true, true, 0)
	header.PackEnd(copyButton, false, false, 0)
	card.PackStart(header, false, false, 0)
	card.PackStart(newWrappedLabel(text), false, false, 0)
	styleClass(card, "dsh-card")
	row, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	row.SetMarginStart(20)
	row.PackStart(card, true, true, 0)
	g.history.PackStart(row, false, false, 0)
	row.ShowAll()
	g.followOutput()
}

// addMessageCard 在历史区追加一张独立消息卡片，用于无角色归属的提示。
func (g *desktopUI) addMessageCard(title, text string) {
	g.addToolCard(title, text)
}

// addReasoning 追加可折叠的 reasoning 文本。
func (g *desktopUI) addReasoning(text string) {
	expander, err := gtk.ExpanderNew(g.tr("思考过程"))
	mustOK(err)
	expander.SetExpanded(false)
	expander.Add(newWrappedLabel(text))
	styleClass(expander, "dsh-thought")
	g.history.PackStart(expander, false, false, 0)
	expander.ShowAll()
}

// copyToClipboard 把文本写入系统剪贴板。
func (g *desktopUI) copyToClipboard(text string) {
	atom := gdk.GdkAtomIntern("CLIPBOARD", false)
	clipboard, err := gtk.ClipboardGet(atom)
	if err != nil {
		return
	}
	clipboard.SetText(text)
}

func (g *desktopUI) addAssistantResponse() *responseView {
	row, content := g.addAssistantRow()
	heading := newHeading(g.tr("助手"))
	styleClass(heading, "dsh-secondary")
	view := &responseView{}
	copyButton, err := gtk.ButtonNewWithLabel(g.tr("复制"))
	mustOK(err)
	styleClass(copyButton, "dsh-ghost")
	styleClass(copyButton, "dsh-copy")
	copyButton.Connect("clicked", func() { g.copyToClipboard(view.answerText) })
	headRow, err := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	mustOK(err)
	headRow.PackStart(heading, false, false, 0)
	headRow.PackEnd(copyButton, false, false, 0)
	content.PackStart(headRow, false, false, 0)

	reasoning, reasoningBuf := newStreamTextView()
	expander, err := gtk.ExpanderNew(g.tr("思考过程"))
	mustOK(err)
	expander.SetExpanded(false)
	expander.Add(reasoning)
	styleClass(expander, "dsh-thought")
	content.PackStart(expander, false, false, 0)

	answer, answerBuf := newStreamTextView()
	answerBuf.SetText(g.tr("正在生成…"))
	styleClass(answer, "dsh-answer")
	content.PackStart(answer, false, false, 0)

	row.ShowAll()
	expander.SetVisible(false)
	view.answer, view.answerBuffer = answer, answerBuf
	view.reasoning, view.reasoningBuffer = reasoning, reasoningBuf
	view.expander = expander
	view.answerPlaceholder = true
	g.followOutput()
	return view
}

// followOutput 在开启自动滚动时把历史区贴到底部。
// 新内容的布局在下一帧才完成，先立即贴底一次并记下待补标志，
// 等 adjustment 变化后由 applyFollowScroll 再补一次。
func (g *desktopUI) followOutput() {
	if !g.autoScroll.GetActive() {
		return
	}
	g.scrollFollowPending = true
	g.applyFollowScroll()
}

// applyFollowScroll 把历史区滚动位置固定到底部，并清除待补标志。
func (g *desktopUI) applyFollowScroll() {
	g.scrollFollowPending = false
	adjustment := g.scroll.GetVAdjustment()
	if adjustment == nil {
		return
	}
	target := adjustment.GetUpper() - adjustment.GetPageSize()
	if adjustment.GetValue() != target {
		adjustment.SetValue(target)
	}
}

// callbacks 的每次调用都属于一个对话 worker。
// 它按固定间隔把累积的分片刷新到界面，保证流式输出既及时又不会每片都重绘。
func (g *desktopUI) callbacks(ctx context.Context) controller.Callbacks {
	var answer, reasoning strings.Builder
	var mu sync.Mutex
	var finished bool
	var timer glib.SourceHandle

	flush := func(final bool) {
		mu.Lock()
		if finished && !final {
			mu.Unlock()
			return
		}
		text, thoughts := answer.String(), reasoning.String()
		mu.Unlock()
		uiThread(func() {
			view := g.response
			if view == nil || view.expander == nil {
				return
			}
			if text != "" {
				if view.answerPlaceholder {
					view.answerBuffer.SetText(text)
					view.answerPlaceholder = false
				} else if delta := text[view.answerInserted:]; delta != "" {
					view.answerBuffer.Insert(view.answerBuffer.GetEndIter(), delta)
				}
				view.answerInserted = len(text)
				view.answerText = text
			} else if final {
				view.answerBuffer.SetText(g.tr("（本次响应无正文，可能包含工具调用。）"))
			}
			if thoughts != "" {
				if delta := thoughts[view.reasoningInserted:]; delta != "" {
					view.reasoningBuffer.Insert(view.reasoningBuffer.GetEndIter(), delta)
				}
				view.reasoningInserted = len(thoughts)
				view.expander.SetVisible(true)
				view.expander.ShowAll()
				view.expander.SetExpanded(true)
			}
			g.followOutput()
		})
	}

	// schedule 在 flushInterval 后触发一次刷新；同一时刻只保留一个定时器。
	schedule := func() {
		mu.Lock()
		if finished || timer != 0 {
			mu.Unlock()
			return
		}
		mu.Unlock()
		var handle glib.SourceHandle
		handle = glib.TimeoutAdd(uint(flushInterval/time.Millisecond), func() bool {
			mu.Lock()
			if timer == handle {
				timer = 0
			}
			mu.Unlock()
			flush(false)
			return false
		})
		mu.Lock()
		timer = handle
		mu.Unlock()
	}

	return controller.Callbacks{
		ResponseStart: func() {
			mu.Lock()
			answer.Reset()
			reasoning.Reset()
			finished = false
			mu.Unlock()
			uiThreadWait(func() {
				if !g.closing && ctx.Err() == nil {
					g.setStatus("正在生成…")
				}
				g.response = g.addAssistantResponse()
			})
		},
		Chunk: func(chunk string, kind agent.LLMChunkContentType) {
			mu.Lock()
			switch kind {
			case agent.ContentReasoning:
				reasoning.WriteString(chunk)
			case agent.ContentAnswer:
				answer.WriteString(chunk)
			}
			mu.Unlock()
			schedule()
		},
		ResponseEnd: func() {
			mu.Lock()
			finished = true
			if timer != 0 {
				glib.SourceRemove(timer)
				timer = 0
			}
			mu.Unlock()
			flush(true)
		},
		Confirm: g.confirmTool,
		ToolResult: func(request controller.ToolRequest, result string, err error) {
			uiThread(func() {
				if err != nil {
					g.addToolCard(g.trf("工具出错: %s", request.Name), result+"\n"+err.Error())
				} else {
					if result == "" {
						result = g.tr("工具未提供展示文本；模型收到的结果会写入会话。")
					}
					g.addToolCard(g.trf("工具结果: %s", request.Name), result)
				}
			})
		},
	}
}

// toolCallText 渲染确认正文。它从请求重建，这样语言切换时无需保留翻译副本。
func (g *desktopUI) toolCallText(request controller.ToolRequest) string {
	arguments := request.Arguments
	var formatted bytes.Buffer
	if json.Indent(&formatted, []byte(arguments), "", "  ") == nil {
		arguments = formatted.String()
	}
	text := g.trf(keyToolCallDetail, request.Name, request.ID, arguments)
	if request.Message != "" {
		text += g.trf(keyToolCallTip, request.Message)
	}
	return text
}

func (g *desktopUI) confirmTool(ctx context.Context, request controller.ToolRequest) bool {
	reply := make(chan bool, 1)
	uiThread(func() {
		if ctx.Err() != nil || g.closing {
			return
		}
		text := g.toolCallText(request)
		g.addToolCard(g.trf("工具调用: %s", request.Name), text)
		g.pending = &pendingTool{request: request, reply: reply}
		g.confirmText.SetText(text)
		g.confirmation.ShowAll()
		g.setStatus("等待工具确认；也可以点击“停止”取消本轮")
	})
	select {
	case <-ctx.Done():
		return false
	case allow := <-reply:
		return allow && ctx.Err() == nil
	}
}

func (g *desktopUI) answerTool(allow bool) {
	pending := g.pending
	if pending == nil {
		return
	}
	g.clearConfirmation()
	if allow {
		g.addToolCard(g.tr("已允许执行"), pending.request.Name)
		g.setStatus("正在执行工具：%s", pending.request.Name)
	} else {
		g.addToolCard(g.tr("已拒绝执行"), pending.request.Name)
		g.setStatus("已拒绝本次工具调用，模型将继续处理…")
	}
	// 即使 worker 刚被取消，也绝不阻塞事件循环。
	select {
	case pending.reply <- allow:
	default:
	}
}

func (g *desktopUI) clearConfirmation() {
	g.pending = nil
	g.confirmation.SetVisible(false)
}
