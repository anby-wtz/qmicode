// Package gui 实现基于 GTK3 的桌面前端。
// 所有 GTK 控件只在 GTK 主线程上访问；controller 在后台 worker 上串行运行，
// 后台结果通过 glib.IdleAdd 回到主线程。
package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"qmicode-go/app/config"
	"qmicode-go/codelib/agent"
	"qmicode-go/gui/controller"

	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"
	"github.com/gotk3/gotk3/pango"
)

// messageColumnWidth 是消息列（消息列表加输入区）的固定宽度，单位像素。
// 固定宽度后，历史滚动区的视口宽度不再随窗口变化，历史标签不会在调整窗口
// 大小时整段重新折行排版；那是拖动窗口卡顿的主要来源。
const messageColumnWidth = 780

type navLabels struct {
	title *gtk.Label
}

type desktopUI struct {
	window         *gtk.Window
	settingsWindow *gtk.Window
	controller     *controller.Controller
	cancel         context.CancelFunc
	busy           bool
	closing        bool
	guiSettings    guiSettings

	// 侧栏
	sidebar          *gtk.Box
	agentButton      *gtk.Button
	modelButton      *gtk.Button
	safetyButton     *gtk.Button
	appearanceButton *gtk.Button
	agentValue       *gtk.Label
	modelValue       *gtk.Label
	sessionValue     *gtk.Label
	safetyValue      *gtk.Label
	sessionList      *gtk.Box
	sessionRows      map[string]*gtk.Button
	sessionRowText   map[string]string
	navButtons       []*gtk.Button
	navTitles        map[*gtk.Button]*gtk.Label

	// 顶部会话标题
	sessionTitle *gtk.Label
	status       *gtk.Label
	retry        *gtk.Button

	// 右下角的上下文占用标签
	contextUsage *gtk.Label

	// 输入区
	buffer      *gtk.TextBuffer
	input       *gtk.TextView
	inputScroll *gtk.ScrolledWindow
	placeholder *gtk.Label
	send        *gtk.Button
	stop        *gtk.Button
	save        *gtk.Button
	newSession  *gtk.Button
	autoScroll  *gtk.CheckButton

	// 对话区
	history *gtk.Box
	scroll  *gtk.ScrolledWindow

	// scrollFollowPending 表示已请求贴底但布局尚未完成，需要在
	// adjustment 变化后补一次滚动，详见 followOutput。
	scrollFollowPending bool

	// 工具确认
	confirmation    *gtk.Box
	confirmTitle    *gtk.Label
	confirmText     *gtk.Label
	allowToolButton *gtk.Button
	denyToolButton  *gtk.Button
	pending         *pendingTool
	response        *responseView

	// statusSource 保留未翻译的原始状态，语言切换时按新语言重绘。
	statusSource statusSource

	// historyPendingRedraw 在本轮流式输出中发生语言切换时置位，
	// 等本轮结束再重建历史，避免丢弃正在刷新的回答视图。
	historyPendingRedraw bool

	// 当前主题的 CSS provider，切换主题时替换。
	cssProvider *gtk.CssProvider
}

type statusSource struct {
	text      string
	args      []any
	localized bool
	set       bool
}

type pendingTool struct {
	request controller.ToolRequest
	reply   chan bool
}

// setStatus 显示可翻译的状态，并记住来源以便语言切换后重绘。
func (g *desktopUI) setStatus(format string, args ...any) {
	g.statusSource = statusSource{text: format, args: args, set: true}
	g.status.SetText(g.trf(format, args...))
}

// setLocalizedStatus 显示下层已经渲染好的状态。
func (g *desktopUI) setLocalizedStatus(status string) {
	g.statusSource = statusSource{text: status, localized: true, set: true}
	g.status.SetText(g.localizeMessage(status))
}

// redrawStatus 用当前语言重绘最后一次状态。
func (g *desktopUI) redrawStatus() {
	source := g.statusSource
	switch {
	case !source.set:
		g.status.SetText("")
	case source.localized:
		g.status.SetText(g.localizeMessage(source.text))
	default:
		g.status.SetText(g.trf(source.text, source.args...))
	}
}

// uiThread 在 GTK 主线程上执行 f。
func uiThread(f func()) {
	glib.IdleAdd(f)
}

// uiThreadWait 在 GTK 主线程上执行 f 并等待完成。
func uiThreadWait(f func()) {
	done := make(chan struct{})
	glib.IdleAdd(func() {
		defer close(done)
		f()
	})
	<-done
}

// Start 必须由 main 调用，GTK 需要拥有平台主循环。
func Start() {
	gtk.Init(nil)

	settings, err := loadGUISettings()
	if err != nil {
		fmt.Fprintln(os.Stderr, "加载 GUI 设置失败，使用默认设置:", err)
	}
	settings = normalizeGUISettings(settings)

	g := &desktopUI{guiSettings: settings}
	g.build()
	if err := g.applyAppearance(); err != nil {
		fmt.Fprintln(os.Stderr, "应用 GUI 外观失败，使用默认外观:", err)
		settings.FontFamily = ""
		g.guiSettings = settings
		_ = g.applyAppearance()
	}
	g.initialize()
	gtk.Main()
}

// navButton 创建侧栏条目：左图标区文字 + 右当前值。
func (g *desktopUI) navButton(label string, onClick func()) (*gtk.Button, *gtk.Label) {
	button, err := gtk.ButtonNew()
	mustOK(err)
	box, err := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)
	mustOK(err)
	title, err := gtk.LabelNew(label)
	mustOK(err)
	title.SetXAlign(0)
	value, err := gtk.LabelNew("")
	mustOK(err)
	value.SetXAlign(1)
	value.SetEllipsize(pango.ELLIPSIZE_END)
	styleClass(title, "dsh-nav-label")
	styleClass(value, "dsh-nav-value")
	box.PackStart(title, false, false, 0)
	box.PackEnd(value, true, true, 0)
	button.Add(box)
	styleClass(button, "dsh-nav")
	button.Connect("clicked", func() { onClick() })
	if g.navTitles == nil {
		g.navTitles = make(map[*gtk.Button]*gtk.Label)
	}
	g.navTitles[button] = title
	return button, value
}

func (g *desktopUI) build() {
	window, err := gtk.WindowNew(gtk.WINDOW_TOPLEVEL)
	mustOK(err)
	window.SetTitle(g.tr("QmiCode"))
	window.SetDefaultSize(1100, 780)
	window.Connect("delete-event", func(*gtk.Window, *gdk.Event) bool {
		g.requestClose()
		return true
	})
	window.Connect("key-press-event", g.onKeyPress)
	g.window = window

	// ---- 侧栏 ----
	sidebar, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	mustOK(err)
	sidebar.SetSizeRequest(268, -1)
	styleClass(sidebar, "dsh-sidebar")
	g.sidebar = sidebar

	brand, err := gtk.LabelNew(g.tr("QmiCode"))
	mustOK(err)
	brand.SetXAlign(0)
	styleClass(brand, "dsh-brand")
	brandMargin, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	brandMargin.SetBorderWidth(14)
	brandMargin.PackStart(brand, true, true, 0)
	sidebar.PackStart(brandMargin, false, false, 0)

	newSession, err := gtk.ButtonNewWithLabel(g.tr("新会话"))
	mustOK(err)
	newSession.Connect("clicked", func() { g.newConversation() })
	styleClass(newSession, "dsh-nav")
	styleClass(newSession, "dsh-new")
	g.newSession = newSession
	newMarg, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	newMarg.SetMarginStart(12)
	newMarg.SetMarginEnd(12)
	newMarg.SetMarginBottom(4)
	newMarg.PackStart(newSession, true, true, 0)
	sidebar.PackStart(newMarg, false, false, 0)

	agentButton, agentValue := g.navButton(g.tr("Agent"), g.chooseAgent)
	modelButton, modelValue := g.navButton(g.tr("模型"), g.chooseModel)
	safetyButton, safetyValue := g.navButton(g.tr("安全"), g.openSafetySettings)
	appearanceButton, _ := g.navButton(g.tr("外观"), g.openSettings)
	g.agentValue, g.modelValue, g.safetyValue = agentValue, modelValue, safetyValue
	g.agentButton, g.modelButton, g.safetyButton, g.appearanceButton = agentButton, modelButton, safetyButton, appearanceButton
	g.navButtons = []*gtk.Button{agentButton, modelButton, appearanceButton, safetyButton}
	navBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 2)
	navBox.SetBorderWidth(8)
	for _, button := range []*gtk.Button{agentButton, modelButton, appearanceButton, safetyButton} {
		navBox.PackStart(button, false, false, 0)
	}
	sidebar.PackStart(navBox, false, false, 0)

	sessionsCaption, err := gtk.LabelNew(g.tr("会话"))
	mustOK(err)
	sessionsCaption.SetXAlign(0)
	styleClass(sessionsCaption, "dsh-caption")
	capMarg, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	capMarg.SetMarginStart(18)
	capMarg.SetMarginTop(10)
	capMarg.SetMarginBottom(4)
	capMarg.PackStart(sessionsCaption, false, false, 0)
	sidebar.PackStart(capMarg, false, false, 0)

	sessionList, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 2)
	mustOK(err)
	sessionList.SetBorderWidth(8)
	g.sessionList = sessionList
	g.sessionRows = make(map[string]*gtk.Button)
	g.sessionRowText = make(map[string]string)
	sessionScroll, err := gtk.ScrolledWindowNew(nil, nil)
	mustOK(err)
	sessionScroll.SetPolicy(gtk.POLICY_NEVER, gtk.POLICY_AUTOMATIC)
	sessionScroll.Add(sessionList)
	sessionScroll.SetVExpand(true)
	sidebar.PackStart(sessionScroll, true, true, 0)

	sidebarSeparator := gtkSeparator()
	sidebar.PackStart(sidebarSeparator, false, false, 0)

	sidebarFooter, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	sidebarFooter.SetBorderWidth(10)
	saveButton, err := gtk.ButtonNewWithLabel(g.tr("保存"))
	mustOK(err)
	saveButton.Connect("clicked", func() { g.saveSession() })
	styleClass(saveButton, "dsh-ghost")
	g.save = saveButton
	saveButton.SetHExpand(true)
	sidebarFooter.PackStart(saveButton, true, true, 0)
	sidebar.PackStart(sidebarFooter, false, false, 0)

	// ---- 右侧对话区 ----
	sessionTitle, err := gtk.LabelNew("")
	mustOK(err)
	sessionTitle.SetXAlign(0)
	styleClass(sessionTitle, "dsh-title")
	g.sessionTitle = sessionTitle

	status, err := gtk.LabelNew("")
	mustOK(err)
	status.SetXAlign(0)
	styleClass(status, "dsh-caption")
	status.SetLineWrap(true)
	g.status = status

	retry, err := gtk.ButtonNewWithLabel(g.tr("重试加载"))
	mustOK(err)
	retry.Connect("clicked", func() { g.initialize() })
	retry.SetNoShowAll(true)
	retry.SetVisible(false)
	styleClass(retry, "dsh-ghost")
	g.retry = retry

	headerLeft, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 2)
	headerLeft.PackStart(sessionTitle, false, false, 0)
	header, err := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)
	mustOK(err)
	header.SetBorderWidth(14)
	header.PackStart(headerLeft, true, true, 0)
	header.PackEnd(retry, false, false, 0)

	statusArea, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	statusArea.SetMarginStart(14)
	statusArea.SetMarginEnd(14)
	statusArea.PackStart(status, true, true, 0)

	// 消息列表
	history, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 14)
	mustOK(err)
	history.SetBorderWidth(18)
	g.history = history
	scroll, err := gtk.ScrolledWindowNew(nil, nil)
	mustOK(err)
	scroll.SetPolicy(gtk.POLICY_NEVER, gtk.POLICY_AUTOMATIC)
	scroll.Add(history)
	scroll.SetVExpand(true)
	g.scroll = scroll
	// 新增内容的布局在下一帧才完成，adjustment 的 upper 随后才增大；
	// followOutput 先按旧值贴底可能落空，这里在 adjustment 变化后补一次，
	// 保证工具卡片等没有流式刷新的场景也能停底部。
	if adjustment := scroll.GetVAdjustment(); adjustment != nil {
		adjustment.Connect("changed", func() {
			if g.scrollFollowPending && g.autoScroll.GetActive() {
				g.applyFollowScroll()
			}
		})
	}

	// 工具确认条
	confirmText, err := gtk.LabelNew("")
	mustOK(err)
	confirmText.SetLineWrap(true)
	confirmText.SetLineWrapMode(pango.WRAP_WORD_CHAR)
	confirmText.SetXAlign(0)
	confirmText.SetSelectable(true)
	g.confirmText = confirmText
	confirmScroll, err := gtk.ScrolledWindowNew(nil, nil)
	mustOK(err)
	confirmScroll.SetPolicy(gtk.POLICY_NEVER, gtk.POLICY_AUTOMATIC)
	confirmScroll.SetSizeRequest(0, 110)
	confirmScroll.Add(confirmText)

	confirmTitle, err := gtk.LabelNew("")
	mustOK(err)
	confirmTitle.SetXAlign(0)
	styleClass(confirmTitle, "dsh-card-title")
	confirmTitle.SetMarkup("<b>" + glib.MarkupEscapeText(g.tr("工具调用确认")) + "</b>")

	allowButton, err := gtk.ButtonNewWithLabel(g.tr("允许本次执行"))
	mustOK(err)
	allowButton.Connect("clicked", func() { g.answerTool(true) })
	styleClass(allowButton, "dsh-primary")
	g.allowToolButton = allowButton

	denyButton, err := gtk.ButtonNewWithLabel(g.tr("拒绝本次执行"))
	mustOK(err)
	denyButton.Connect("clicked", func() { g.answerTool(false) })
	g.denyToolButton = denyButton

	confirmButtons, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)
	confirmButtons.PackEnd(denyButton, false, false, 0)
	confirmButtons.PackEnd(allowButton, false, false, 0)

	g.confirmTitle = confirmTitle
	confirmation, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 8)
	mustOK(err)
	confirmation.PackStart(confirmTitle, false, false, 0)
	confirmation.PackStart(confirmScroll, true, true, 0)
	confirmation.PackStart(confirmButtons, false, false, 0)
	styleClass(confirmation, "dsh-confirm")
	confirmation.SetNoShowAll(true)
	confirmation.SetVisible(false)
	g.confirmation = confirmation

	// 输入区
	input, err := gtk.TextViewNew()
	mustOK(err)
	input.SetWrapMode(gtk.WRAP_WORD_CHAR)
	input.SetAcceptsTab(false)
	input.SetLeftMargin(10)
	input.SetRightMargin(10)
	input.SetTopMargin(8)
	input.SetBottomMargin(8)
	input.Connect("key-press-event", g.onInputKeyPress)
	input.Connect("focus-in-event", func(interface{}, *gdk.Event) bool {
		g.placeholder.SetVisible(false)
		return false
	})
	input.Connect("focus-out-event", func(interface{}, *gdk.Event) bool {
		if strings.TrimSpace(g.inputText()) == "" {
			g.placeholder.SetVisible(true)
		}
		return false
	})
	styleClass(input, "dsh-input")
	input.Connect("button-press-event", func(interface{}, *gdk.Event) bool {
		// GtkTextView 的默认处理会把光标所在行滚进可视范围；输入内容较多行、
		// 光标在屏幕外时，点击输入框会突然跳到文本末尾。这里记住点击前的
		// 滚动位置，默认处理完成后再恢复，点击就不会引起滚动。
		adjustment := g.inputScroll.GetVAdjustment()
		if adjustment == nil {
			return false
		}
		value := adjustment.GetValue()
		glib.IdleAdd(func() { adjustment.SetValue(value) })
		return false
	})
	buf, err := input.GetBuffer()
	mustOK(err)
	g.buffer = buf
	buf.Connect("changed", func() {
		if g.placeholder != nil {
			g.placeholder.SetVisible(strings.TrimSpace(g.inputText()) == "")
		}
	})
	g.input = input

	inputScroll, err := gtk.ScrolledWindowNew(nil, nil)
	mustOK(err)
	inputScroll.SetPolicy(gtk.POLICY_NEVER, gtk.POLICY_AUTOMATIC)
	inputScroll.SetSizeRequest(0, 74)
	inputScroll.Add(input)
	styleClass(inputScroll, "dsh-input-scroll")
	g.inputScroll = inputScroll

	placeholder, err := gtk.LabelNew(g.tr("输入消息，Enter 发送，Shift+Enter 换行"))
	mustOK(err)
	placeholder.SetXAlign(0)
	placeholder.SetMarginStart(14)
	placeholder.SetMarginTop(10)
	styleClass(placeholder, "dsh-placeholder")
	g.placeholder = placeholder

	inputOverlay, err := gtk.OverlayNew()
	mustOK(err)
	inputOverlay.Add(inputScroll)
	inputOverlay.AddOverlay(placeholder)
	inputOverlay.SetOverlayPassThrough(placeholder, true)

	send, err := gtk.ButtonNewWithLabel(g.tr("发送"))
	mustOK(err)
	send.Connect("clicked", func() { g.sendMessage() })
	styleClass(send, "dsh-send")
	g.send = send

	stop, err := gtk.ButtonNewWithLabel(g.tr("停止"))
	mustOK(err)
	stop.Connect("clicked", func() { g.stopTask() })
	g.stop = stop

	autoScroll, err := gtk.CheckButtonNewWithLabel(g.tr("自动滚动"))
	mustOK(err)
	autoScroll.SetActive(true)
	styleClass(autoScroll, "dsh-check")
	g.autoScroll = autoScroll
	// 勾选自动滚动时立即贴底，让视图跳转到最新内容。
	autoScroll.Connect("toggled", func() {
		if autoScroll.GetActive() {
			g.followOutput()
		}
	})

	contextUsage, err := gtk.LabelNew("")
	mustOK(err)
	contextUsage.SetXAlign(1)
	styleClass(contextUsage, "dsh-caption")
	g.contextUsage = contextUsage
	g.setContextUsage(0)

	composerBottom, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)
	composerBottom.PackStart(autoScroll, false, false, 0)
	composerBottom.PackEnd(send, false, false, 0)
	composerBottom.PackEnd(stop, false, false, 0)
	composerBottom.PackEnd(contextUsage, false, false, 0)

	composer, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 6)
	mustOK(err)
	composer.PackStart(confirmation, false, false, 0)
	composer.PackStart(inputOverlay, false, true, 0)
	composer.PackStart(composerBottom, false, false, 0)
	styleClass(composer, "dsh-composer")
	composerMargin, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 0)
	composerMargin.SetBorderWidth(10)
	composerMargin.PackStart(composer, false, false, 0)

	// 组装
	rightColumn, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 0)
	mustOK(err)
	rightColumn.PackStart(header, false, false, 0)
	rightColumn.PackStart(gtkSeparator(), false, false, 0)
	rightColumn.PackStart(statusArea, false, false, 0)

	// 消息列固定宽度并居中，消息列表与输入区因此等宽对齐。滚动区视口宽度恒定，
	// 历史标签不再随窗口大小变化重新折行。
	contentColumn, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 0)
	mustOK(err)
	contentColumn.SetSizeRequest(messageColumnWidth, -1)
	contentColumn.SetHAlign(gtk.ALIGN_CENTER)
	contentColumn.PackStart(scroll, true, true, 0)
	contentColumn.PackStart(composerMargin, false, false, 0)
	rightColumn.PackStart(contentColumn, true, true, 0)

	root, err := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	mustOK(err)
	root.PackStart(sidebar, false, false, 0)
	root.PackStart(rightColumn, true, true, 0)
	window.Add(root)
	window.ShowAll()
}

func mustOK(err error) {
	if err != nil {
		panic(err)
	}
}

// onKeyPress 处理窗口级快捷键：Ctrl+S 保存，Ctrl+Enter 发送。
func (g *desktopUI) onKeyPress(_ interface{}, event *gdk.Event) bool {
	key := gdk.EventKeyNewFromEvent(event)
	if key.State()&uint(gdk.CONTROL_MASK) == 0 {
		return false
	}
	switch key.KeyVal() {
	case gdk.KEY_s:
		g.saveSession()
		return true
	case gdk.KEY_Return, gdk.KEY_KP_Enter:
		g.sendMessage()
		return true
	}
	return false
}

// onInputKeyPress 处理输入框内的快捷键：Enter 直接发送，Shift+Enter 插入换行。
// Ctrl+S 与 Ctrl+Enter 由窗口级处理器负责。
func (g *desktopUI) onInputKeyPress(_ interface{}, event *gdk.Event) bool {
	key := gdk.EventKeyNewFromEvent(event)
	switch key.KeyVal() {
	case gdk.KEY_Return, gdk.KEY_KP_Enter:
		if key.State()&uint(gdk.SHIFT_MASK) != 0 {
			// Shift+Enter 不拦截，交给默认处理插入换行。
			return false
		}
		g.sendMessage()
		return true
	}
	return false
}

func (g *desktopUI) inputText() string {
	start, end := g.buffer.GetBounds()
	text, err := g.buffer.GetText(start, end, true)
	if err != nil {
		return ""
	}
	return text
}

func (g *desktopUI) setInputText(text string) {
	g.buffer.SetText(text)
}

func (g *desktopUI) setBusy(busy bool) {
	g.busy = busy
	if !busy && g.historyPendingRedraw {
		g.historyPendingRedraw = false
		if g.controller != nil {
			g.displayHistory(g.controller.History())
		}
	}
	g.input.SetSensitive(false)
	g.send.SetSensitive(false)
	g.save.SetSensitive(false)
	g.newSession.SetSensitive(false)
	g.retry.SetSensitive(false)
	g.setSidebarSensitive(false)
	g.stop.SetSensitive(false)
	if busy {
		if g.cancel != nil && !g.closing {
			g.stop.SetSensitive(true)
		}
		return
	}
	if g.closing {
		return
	}
	if g.controller == nil {
		g.retry.SetVisible(true)
		g.retry.SetSensitive(true)
		return
	}
	g.retry.SetVisible(false)
	g.input.SetSensitive(true)
	if g.controller.Info().HasModel {
		g.send.SetSensitive(true)
	} else {
		g.send.SetSensitive(false)
	}
	g.save.SetSensitive(true)
	g.newSession.SetSensitive(true)
	g.setSidebarSensitive(true)
}

// setSidebarSensitive 启用或禁用侧栏导航按钮。
func (g *desktopUI) setSidebarSensitive(sensitive bool) {
	for _, button := range g.navButtons {
		button.SetSensitive(sensitive)
	}
}

// gtkSeparator 创建一个横向分隔线。
func gtkSeparator() *gtk.Separator {
	separator, err := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	mustOK(err)
	return separator
}

func (g *desktopUI) initialize() {
	if g.busy || g.closing || g.controller != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel
	g.setBusy(true)
	g.setStatus("正在加载配置…")
	go func() {
		defer cancel()
		c, err := controller.New(ctx, config.DefaultConfig, func(status string) {
			uiThread(func() {
				if !g.closing && ctx.Err() == nil {
					g.setLocalizedStatus(status)
				}
			})
		})
		var info controller.Info
		if c != nil {
			info = c.Info()
		}
		uiThread(func() {
			g.cancel = nil
			g.controller = c
			g.setBusy(false)
			if g.closing {
				g.beginClose()
				return
			}
			if err != nil {
				g.setStatus("加载失败；修正配置后点击“重新加载配置”")
				g.addMessageCard(g.tr("加载失败"), g.localizeError(err).Error())
				return
			}
			g.showInfo(info)
			if !info.HasModel {
				g.setStatus("请先配置模型；点击“切换模型”添加或选择模型")
			}
			g.input.GrabFocus()
			g.refreshSessions()
		})
	}()
}

func (g *desktopUI) showInfo(info controller.Info) {
	modelName := info.ModelName
	if !info.HasModel {
		modelName = g.tr("未配置")
	}
	g.setContextUsage(info.Usage)
	g.sessionTitle.SetText(info.SessionName)
	if g.agentValue != nil {
		g.agentValue.SetText(info.AgentName)
	}
	if g.modelValue != nil {
		g.modelValue.SetText(modelName)
	}
	if g.safetyValue != nil {
		if info.NeedConfirm {
			g.safetyValue.SetText(g.tr("需确认"))
		} else {
			g.safetyValue.SetText(g.tr("自动执行"))
		}
	}
}

// setContextUsage 刷新右下角的上下文占用标签。Usage 即当前上下文窗口占用的 token 数。
func (g *desktopUI) setContextUsage(usage int) {
	g.contextUsage.SetText(g.trf("占用上下文: %d tokens", usage))
}

// refreshSessions 在后台读取会话列表后刷新侧栏。
func (g *desktopUI) refreshSessions() {
	if g.controller == nil {
		return
	}
	c := g.controller
	current := c.Info().SessionName
	go func() {
		names, err := c.ListSessions()
		if err != nil {
			return
		}
		uiThread(func() {
			if g.controller != c {
				return
			}
			g.setSessionRows(names, current)
		})
	}()
}

// setSessionRows 重建侧栏的会话列表。
func (g *desktopUI) setSessionRows(names []string, current string) {
	children := g.sessionList.GetChildren()
	if children != nil {
		children.Foreach(func(item interface{}) {
			if widget, ok := item.(*gtk.Widget); ok {
				g.sessionList.Remove(widget)
			}
		})
	}
	g.sessionRows = make(map[string]*gtk.Button, len(names))
	g.sessionRowText = make(map[string]string, len(names))
	// ListSessions 已按 json 文件修改时间降序返回，最新修改的会话排在最上面，直接按顺序渲染。
	for _, name := range names {
		label, err := gtk.LabelNew(name)
		mustOK(err)
		label.SetXAlign(0)
		label.SetEllipsize(pango.ELLIPSIZE_MIDDLE)
		button, err := gtk.ButtonNew()
		mustOK(err)
		button.Add(label)
		styleClass(button, "dsh-nav")
		rowName := name
		button.Connect("clicked", func() { g.selectSession(rowName) })
		if name == current {
			styleClass(button, "dsh-nav-active")
		}
		g.sessionList.PackStart(button, false, false, 0)
		button.ShowAll()
		g.sessionRows[name] = button
		g.sessionRowText[name] = name
	}
}

// selectSession 加载用户点击的历史会话。
func (g *desktopUI) selectSession(name string) {
	if g.busy || g.closing || g.controller == nil {
		return
	}
	if name == g.controller.Info().SessionName {
		return
	}
	g.runManagement("正在保存当前会话并加载所选会话…", "会话已加载", true,
		func(_ context.Context, c *controller.Controller) error { return c.LoadSession(name) })
}

func (g *desktopUI) runManagement(status, success string, reloadHistory bool, operation func(context.Context, *controller.Controller) error) {
	if g.busy || g.closing || g.controller == nil {
		return
	}
	c := g.controller
	ctx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel
	g.setBusy(true)
	g.setStatus(status)
	go func() {
		err := operation(ctx, c)
		info := c.Info()
		var history []controller.HistoryItem
		if reloadHistory {
			history = c.History()
		}
		uiThread(func() {
			cancel()
			g.cancel = nil
			g.showInfo(info)
			g.setBusy(false)
			if err != nil {
				g.setStatus("操作失败")
				if !g.closing {
					g.showError(err, g.window)
				}
			} else {
				g.setStatus(success)
				if reloadHistory {
					g.displayHistory(history)
				}
			}
			if g.closing {
				g.beginClose()
			}
			g.refreshSessions()
		})
	}()
}

func (g *desktopUI) showError(err error, parent *gtk.Window) {
	g.showMessage(parent, gtk.MESSAGE_ERROR, g.tr("错误"), g.localizeError(err).Error())
}

// showMessage 显示带确定按钮的消息对话框。
func (g *desktopUI) showMessage(parent *gtk.Window, kind gtk.MessageType, title, text string) {
	flags := gtk.DialogFlags(gtk.DIALOG_MODAL | gtk.DIALOG_DESTROY_WITH_PARENT)
	var dialog *gtk.MessageDialog
	if parent != nil {
		dialog = gtk.MessageDialogNew(parent, flags, kind, gtk.BUTTONS_OK, "%s", text)
	} else {
		dialog = gtk.MessageDialogNew(nil, flags, kind, gtk.BUTTONS_OK, "%s", text)
	}
	dialog.SetTitle(title)
	dialog.Connect("response", func(d *gtk.MessageDialog, response int) { d.Destroy() })
	dialog.ShowAll()
}

// showConfirm 显示是/否确认对话框，选择后调用 onAnswer。
func (g *desktopUI) showConfirm(parent *gtk.Window, title, text string, onAnswer func(bool)) {
	flags := gtk.DialogFlags(gtk.DIALOG_MODAL | gtk.DIALOG_DESTROY_WITH_PARENT)
	var dialog *gtk.MessageDialog
	if parent != nil {
		dialog = gtk.MessageDialogNew(parent, flags, gtk.MESSAGE_QUESTION, gtk.BUTTONS_YES_NO, "%s", text)
	} else {
		dialog = gtk.MessageDialogNew(nil, flags, gtk.MESSAGE_QUESTION, gtk.BUTTONS_YES_NO, "%s", text)
	}
	dialog.SetTitle(title)
	dialog.Connect("response", func(d *gtk.MessageDialog, response int) {
		answer := response == int(gtk.RESPONSE_YES)
		d.Destroy()
		onAnswer(answer)
	})
	dialog.ShowAll()
}

// showInfoDialog 显示信息对话框。
func (g *desktopUI) showInfoDialog(title, text string) {
	g.showMessage(g.window, gtk.MESSAGE_INFO, title, text)
}

// newFormDialog 创建带确定/取消按钮的表单对话框，返回对话框和内容网格。
func (g *desktopUI) newFormDialog(title, okLabel string) (*gtk.Dialog, *gtk.Grid) {
	dialog, err := gtk.DialogNewWithButtons(title, g.window,
		gtk.DialogFlags(gtk.DIALOG_MODAL|gtk.DIALOG_DESTROY_WITH_PARENT),
		[]interface{}{g.tr("取消"), gtk.RESPONSE_CANCEL},
		[]interface{}{okLabel, gtk.RESPONSE_OK})
	mustOK(err)
	dialog.SetDefaultResponse(gtk.RESPONSE_OK)
	dialog.SetDefaultSize(480, 0)
	area, err := dialog.GetContentArea()
	mustOK(err)
	area.SetBorderWidth(12)
	grid, err := gtk.GridNew()
	mustOK(err)
	grid.SetRowSpacing(8)
	grid.SetColumnSpacing(12)
	area.PackStart(grid, true, true, 0)
	return dialog, grid
}

// formRow 在网格中追加一行表单。
func formRow(grid *gtk.Grid, row int, labelText string, w gtk.IWidget) {
	label, err := gtk.LabelNew(labelText)
	mustOK(err)
	label.SetXAlign(0)
	label.SetMarginTop(4)
	grid.Attach(label, 0, row, 1, 1)
	grid.Attach(w, 1, row, 1, 1)
}

// textEntry 创建一个带占位文本的输入框。
func (g *desktopUI) textEntry(placeholder string) *gtk.Entry {
	entry, err := gtk.EntryNew()
	mustOK(err)
	entry.SetPlaceholderText(placeholder)
	return entry
}

func (g *desktopUI) chooseAgent() {
	if g.busy || g.controller == nil {
		return
	}
	c := g.controller
	go func() {
		names, err := c.ListAgents()
		uiThread(func() {
			if err != nil {
				g.showError(err, g.window)
				return
			}
			if len(names) == 0 {
				g.showInfoDialog(g.tr("没有 Agent"), g.tr("配置目录中没有可用的 Agent。"))
				return
			}
			current := c.Info().AgentName
			selection, err := gtk.ComboBoxTextNew()
			mustOK(err)
			for _, name := range names {
				selection.Append(name, name)
			}
			selection.SetActiveID(current)
			g.showSelectionDialog(g.tr("切换 Agent"), g.tr("应用"), g.tr("Agent"), selection, func() string {
				selected := selection.GetActiveID()
				if selected == "" || selected == current {
					return ""
				}
				return selected
			}, func(name string) {
				g.runManagement("正在切换 Agent 并连接其 MCP 工具…", "Agent 已切换", false,
					func(ctx context.Context, c *controller.Controller) error {
						return c.SwitchAgent(ctx, name, func(status string) {
							uiThread(func() { g.setLocalizedStatus(status) })
						})
					})
			})
		})
	}()
}

// showSelectionDialog 显示只有一个下拉选择的对话框。
// selected 返回空串表示不执行操作。
func (g *desktopUI) showSelectionDialog(title, okLabel, fieldLabel string, selection *gtk.ComboBoxText, selected func() string, apply func(string)) {
	dialog, err := gtk.DialogNewWithButtons(title, g.window,
		gtk.DialogFlags(gtk.DIALOG_MODAL|gtk.DIALOG_DESTROY_WITH_PARENT),
		[]interface{}{g.tr("取消"), gtk.RESPONSE_CANCEL},
		[]interface{}{okLabel, gtk.RESPONSE_OK})
	mustOK(err)
	dialog.SetDefaultResponse(gtk.RESPONSE_OK)
	area, err := dialog.GetContentArea()
	mustOK(err)
	area.SetSpacing(8)
	area.SetBorderWidth(12)
	label, err := gtk.LabelNew(fieldLabel)
	mustOK(err)
	label.SetXAlign(0)
	area.PackStart(label, false, false, 0)
	area.PackStart(selection, false, false, 0)
	dialog.Connect("response", func(d *gtk.Dialog, response int) {
		value := ""
		ok := response == int(gtk.RESPONSE_OK)
		if ok {
			value = selected()
		}
		d.Destroy()
		if ok && value != "" {
			apply(value)
		}
	})
	dialog.ShowAll()
}

func (g *desktopUI) chooseModel() {
	if g.busy || g.controller == nil {
		return
	}
	c := g.controller
	go func() {
		names, err := c.ListModels()
		uiThread(func() {
			if err != nil {
				g.showError(err, g.window)
				return
			}
			if len(names) == 0 {
				g.createModel()
				return
			}
			current := c.Info().ModelName
			selection, err := gtk.ComboBoxTextNew()
			mustOK(err)
			for _, name := range names {
				selection.Append(name, name)
			}
			selection.SetActiveID(current)
			g.showModelDialog(selection, current)
		})
	}()
}

func (g *desktopUI) showModelDialog(selection *gtk.ComboBoxText, current string) {
	dialog, err := gtk.DialogNewWithButtons(g.tr("切换模型"), g.window,
		gtk.DialogFlags(gtk.DIALOG_MODAL|gtk.DIALOG_DESTROY_WITH_PARENT),
		[]interface{}{g.tr("取消"), gtk.RESPONSE_CANCEL},
		[]interface{}{g.tr("应用并设为默认"), gtk.RESPONSE_OK})
	mustOK(err)
	dialog.SetDefaultResponse(gtk.RESPONSE_OK)
	area, err := dialog.GetContentArea()
	mustOK(err)
	area.SetSpacing(8)
	area.SetBorderWidth(12)
	label, err := gtk.LabelNew(g.tr("模型配置"))
	mustOK(err)
	label.SetXAlign(0)
	area.PackStart(label, false, false, 0)
	area.PackStart(selection, false, false, 0)
	create, err := gtk.ButtonNewWithLabel(g.tr("添加 OpenAI 兼容模型…"))
	mustOK(err)
	create.Connect("clicked", func() {
		dialog.Destroy()
		g.createModel()
	})
	area.PackStart(create, false, false, 0)
	dialog.Connect("response", func(d *gtk.Dialog, response int) {
		value := ""
		ok := response == int(gtk.RESPONSE_OK)
		if ok {
			value = selection.GetActiveID()
		}
		d.Destroy()
		if ok && value != "" && value != current {
			name := value
			g.runManagement("正在切换模型…", "模型已切换并设为默认", false,
				func(_ context.Context, c *controller.Controller) error { return c.SwitchModel(name) })
		}
	})
	dialog.ShowAll()
}

func (g *desktopUI) createModel() {
	if g.busy || g.closing || g.controller == nil {
		return
	}
	name := g.textEntry(g.tr("例如：local-qwen"))
	baseURL := g.textEntry("https://api.openai.com/v1")
	apiKey, err := gtk.EntryNew()
	mustOK(err)
	apiKey.SetVisibility(false)
	apiKey.SetPlaceholderText(g.tr("可留空，配置文件会以明文保存"))
	modelID := g.textEntry(g.tr("例如：gpt-4o-mini"))

	dialog, grid := g.newFormDialog(g.tr("添加模型配置"), g.tr("保存并切换"))
	formRow(grid, 0, g.tr("名称"), name)
	formRow(grid, 1, g.tr("Base URL"), baseURL)
	formRow(grid, 2, g.tr("API Key"), apiKey)
	formRow(grid, 3, g.tr("模型 ID"), modelID)

	errorLabel, err := gtk.LabelNew("")
	mustOK(err)
	errorLabel.SetXAlign(0)
	errorLabel.SetLineWrap(true)
	styleClass(errorLabel, "dsh-error")
	errorLabel.SetVisible(false)
	area, err := dialog.GetContentArea()
	mustOK(err)
	area.PackStart(errorLabel, false, false, 0)

	dialog.Connect("response", func(d *gtk.Dialog, response int) {
		if response != int(gtk.RESPONSE_OK) {
			d.Destroy()
			return
		}
		nameValue, existErr := name.GetText()
		mustOK(existErr)
		baseURLValue, existErr := baseURL.GetText()
		mustOK(existErr)
		apiKeyValue, existErr := apiKey.GetText()
		mustOK(existErr)
		modelValue, existErr := modelID.GetText()
		mustOK(existErr)
		if message := g.validateModelForm(nameValue, baseURLValue, modelValue); message != "" {
			errorLabel.SetText(message)
			errorLabel.SetVisible(true)
			return
		}
		d.Destroy()
		g.runManagement("正在保存并切换模型…", "模型配置已保存并设为默认", false,
			func(_ context.Context, c *controller.Controller) error {
				return c.CreateModel(nameValue, baseURLValue, apiKeyValue, modelValue)
			})
	})
	dialog.ShowAll()
}

// validateModelForm 返回空串表示表单有效。
func (g *desktopUI) validateModelForm(name, baseURL, modelID string) string {
	for _, item := range []struct {
		value   string
		message string
	}{
		{name, "配置名称不能为空"},
		{baseURL, "Base URL 不能为空"},
		{modelID, "模型 ID 不能为空"},
	} {
		if strings.TrimSpace(item.value) == "" {
			return g.tr(item.message)
		}
	}
	return ""
}

func (g *desktopUI) openSafetySettings() {
	if g.busy || g.controller == nil {
		return
	}
	needConfirm := g.controller.Info().NeedConfirm
	confirmCheck, err := gtk.CheckButtonNewWithLabel(g.tr("每次执行工具调用前都要求确认"))
	mustOK(err)
	confirmCheck.SetActive(needConfirm)
	warning, err := gtk.LabelNew(g.tr("工具会在当前真实系统环境中运行；目前没有沙箱。关闭确认后，模型可能自动执行工具。"))
	mustOK(err)
	warning.SetLineWrap(true)
	warning.SetXAlign(0)
	warning.SetLineWrapMode(pango.WRAP_WORD_CHAR)
	warning.SetMaxWidthChars(50)
	styleClass(warning, "dsh-secondary")

	dialog, grid := g.newFormDialog(g.tr("安全配置"), g.tr("保存"))
	formRow(grid, 0, g.tr("工具执行"), confirmCheck)
	formRow(grid, 1, g.tr("运行环境"), warning)
	dialog.Connect("response", func(d *gtk.Dialog, response int) {
		ok := response == int(gtk.RESPONSE_OK)
		value := confirmCheck.GetActive()
		d.Destroy()
		if ok && value != needConfirm {
			g.runManagement("正在保存安全配置…", "安全配置已保存", false,
				func(_ context.Context, c *controller.Controller) error { return c.SetNeedConfirm(value) })
		}
	})
	dialog.ShowAll()
}

// displayHistory 清空并重建历史消息。
func (g *desktopUI) displayHistory(items []controller.HistoryItem) {
	g.clearHistory()
	g.response = nil
	for _, item := range items {
		text := item.Text
		if item.AttachmentCount > 0 {
			if text != "" {
				text += "\n"
			}
			text += g.trf("（包含 %d 个附件）", item.AttachmentCount)
		}
		if len(item.ToolCallNames) > 0 {
			if text != "" {
				text += "\n"
			}
			text += g.trf("工具调用：%s", strings.Join(item.ToolCallNames, g.listSeparator()))
		}
		if text == "" && item.Reasoning != "" {
			text = g.tr("（此消息只有 reasoning 内容）")
		}
		switch item.Role {
		case "user":
			g.addUserBubble(text)
		case "tool":
			g.addToolCard(g.tr("工具结果"), text)
		case "compact":
			g.addAssistantBlock(g.tr("上下文摘要"), text, item.Reasoning)
		default:
			g.addAssistantBlock(g.tr("助手"), text, item.Reasoning)
		}
	}
	g.followOutput()
}

// clearHistory 移除历史区所有子控件。
func (g *desktopUI) clearHistory() {
	children := g.history.GetChildren()
	if children == nil {
		return
	}
	children.Foreach(func(item interface{}) {
		if widget, ok := item.(*gtk.Widget); ok {
			g.history.Remove(widget)
		}
	})
}

func (g *desktopUI) sendMessage() {
	if g.busy || g.closing || g.controller == nil {
		return
	}
	if !g.controller.Info().HasModel {
		g.setStatus("请先点击“切换模型”配置模型")
		return
	}
	prompt := g.inputText()
	if strings.TrimSpace(prompt) == "" {
		return
	}
	g.setInputText("")
	g.addUserBubble(prompt)
	ctx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel
	g.setBusy(true)
	g.setStatus("正在请求模型…")
	c := g.controller
	callbacks := g.callbacks(ctx)
	go func() {
		defer cancel()
		err := c.Run(ctx, prompt, callbacks)
		info := c.Info()
		uiThread(func() {
			g.cancel = nil
			g.clearConfirmation()
			g.showInfo(info)
			g.setBusy(false)
			var saveErr *controller.SaveError
			switch {
			case err == nil:
				// 正常完成不显示状态，只清空上一次的提示。
				g.setStatus("")
			case errors.As(err, &saveErr):
				g.addMessageCard(g.tr("会话保存失败"), g.localizeError(err).Error())
				g.setStatus("保存失败；请点击“保存”重试")
			case errors.Is(err, agent.ErrInterrupted):
				g.addMessageCard(g.tr("已停止"), g.tr("本轮已取消；会话已按现有 Runtime 的结果保存。"))
				g.setStatus("已停止，会话已保存")
			default:
				g.addMessageCard(g.tr("本轮出错"), g.localizeError(err).Error()+"\n"+g.tr("会话已按现有 Runtime 的结果保存。"))
				g.setStatus("请求出错，会话已保存")
			}
			if g.closing {
				g.beginClose()
				return
			}
			g.input.GrabFocus()
			g.refreshSessions()
		})
	}()
}

func (g *desktopUI) stopTask() {
	if g.cancel != nil {
		g.cancel()
		g.stop.SetSensitive(false)
		g.clearConfirmation()
		g.setStatus("正在停止并保存，请等待当前任务收尾…")
	}
}

func (g *desktopUI) saveSession() {
	g.sessionOperation(false)
}

func (g *desktopUI) newConversation() {
	g.sessionOperation(true)
}

func (g *desktopUI) sessionOperation(newSession bool) {
	if g.busy || g.closing || g.controller == nil {
		return
	}
	g.setBusy(true)
	g.setStatus("正在保存…")
	c := g.controller
	go func() {
		var err error
		if newSession {
			err = c.NewSession()
		} else {
			err = c.Save()
		}
		info := c.Info()
		uiThread(func() {
			g.setBusy(false)
			if err != nil {
				g.addMessageCard(g.tr("保存失败"), g.localizeError(err).Error())
				g.setStatus("保存失败；可点击“保存”重试")
			} else {
				if newSession {
					g.clearHistory()
					g.response = nil
				}
				g.showInfo(info)
				if newSession {
					g.setStatus("新会话已创建，上一会话已保存")
				} else {
					g.setStatus("已保存")
				}
			}
			if g.closing {
				g.beginClose()
			}
			g.refreshSessions()
		})
	}()
}

func (g *desktopUI) requestClose() {
	if g.closing {
		return
	}
	g.closing = true
	if g.busy {
		g.stopTask()
		g.setBusy(true)
		g.setStatus("正在取消任务并保存，完成后退出…")
		return
	}
	g.beginClose()
}

func (g *desktopUI) beginClose() {
	if g.controller == nil {
		g.releaseAndClose()
		return
	}
	g.setBusy(true)
	g.setStatus("正在保存会话…")
	c := g.controller
	go func() {
		err := c.Save()
		uiThread(func() {
			if err != nil {
				g.closing = false
				g.setBusy(false)
				g.setStatus("退出前保存失败")
				g.addMessageCard(g.tr("保存失败"), g.localizeError(err).Error())
				g.showConfirm(g.window, g.tr("保存失败"),
					g.localizeError(err).Error()+"\n\n"+g.tr("仍要退出吗？未保存内容可能丢失。"),
					func(exit bool) {
						if exit && !g.busy {
							g.closing = true
							g.releaseAndClose()
						}
					})
				return
			}
			g.releaseAndClose()
		})
	}()
}

func (g *desktopUI) releaseAndClose() {
	g.setBusy(true)
	g.setStatus("正在清理 GUI 子进程并关闭资源…")
	c := g.controller
	go func() {
		// 退出清理属于 GUI。共享的工具/运行时进程管理保持原样，不做替换或修改。
		if err := killChildProcessTree(); err != nil {
			fmt.Fprintln(os.Stderr, "GUI 退出时清理子进程失败:", err)
		}
		if c != nil {
			if err := c.Close(); err != nil {
				fmt.Fprintln(os.Stderr, "关闭 MCP 连接失败:", err)
			}
		}
		uiThread(g.closeWindow)
	}()
}

func (g *desktopUI) closeWindow() {
	if g.settingsWindow != nil {
		settingsWindow := g.settingsWindow
		g.settingsWindow = nil
		settingsWindow.Close()
	}
	if g.cssProvider != nil {
		if screen, err := gdk.ScreenGetDefault(); err == nil {
			gtk.RemoveProviderForScreen(screen, g.cssProvider)
		}
	}
	g.window.Destroy()
	gtk.MainQuit()
}
