package command

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	appsess "qmicode-go/app/session"
	"qmicode-go/codelib/agent"
	"qmicode-go/codelib/session"
	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
	shellutils "qmicode-go/shell/utils"
)

func color(role string) string {
	switch role {
	case "user":
		return term.Cyan
	case "assistant":
		return term.LightGray + term.Bold
	}
	return ""
}

// renderMessages 把会话的完整历史（含 compact 记录）渲染为带颜色的文本。
func renderMessages(sess *session.LLMSession) (string, error) {
	var res strings.Builder

	var msgs []*session.LLMMessage
	for _, msg := range sess.MessagesTree.IterFromChild(sess.CurrentIndex) {
		msgs = append(msgs, msg)
	}

	for i := len(msgs) - 1; i >= 0; i-- {
		msg := msgs[i]
		role := msg.Role
		switch role {
		case "user", "assistant":
			if msg.Content.Text != nil {
				res.WriteString(fmt.Sprintf("%s%s%s\n", color(role), *msg.Content.Text, term.Reset))
			}
		case "compact":
			if msg.Content.Text != nil {
				res.WriteString(fmt.Sprintf("%s%sCompact:%s\n", term.Green, term.Bold, term.Reset))
				res.WriteString(fmt.Sprintf("%s%s%s\n", color("assistant"), *msg.Content.Text, term.Reset))
			}
		default:
			continue
		}
	}

	return res.String(), nil
}

// Compact 处理 /compact：压缩上下文。
// result 由 shell 包注入（resCallback），用于流式输出 reasoning/answer。
func Compact(app *appstate.App, result agent.ChunkResultFuncCallback, args []string) bool {
	if rejectTooManyArgs("Usage: /compact", args, 0) {
		return false
	}
	if err := app.Rt.Compact(context.Background(), app.Ag, app.Model, app.Sess, result); err != nil {
		if errors.Is(err, agent.ErrInterrupted) {
			fmt.Printf("\n%s[Interrupted]%s Compact aborted, session unchanged.%s\n", term.Yellow, term.Reset, term.Reset)
		} else {
			fmt.Printf("%sError during compact: %v%s\n", term.Red, err.Error(), term.Reset)
		}
		return false
	}
	fmt.Printf("\n%s%sCompact Complete!%s\n", term.Green, term.Bold, term.Reset)
	return false
}

// ShowSession 处理 /shsess：显示当前会话名。
func ShowSession(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /shsess", args, 0) {
		return false
	}
	fmt.Printf("%sSession name:%s%s\n", term.Magenta, term.Reset, app.Sess.Name)
	return false
}

// ListSession 处理 /lssess：列出全部会话，并标记当前会话。
func ListSession(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /lssess", args, 0) {
		return false
	}
	names, err := appsess.ListSessions(app.Conf)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	fmt.Print(term.Yellow)
	for i := range names {
		fmt.Print(names[i])
		if names[i] == app.Sess.Name {
			fmt.Print(term.Green)
			fmt.Print("*(current)")
			fmt.Print(term.Reset)
			fmt.Print(term.Yellow)
		}
		fmt.Println()
	}
	fmt.Print(term.Reset)
	return false
}

// LoadSession 处理 /lsess：加载会话并重绘历史。
// 后置参数为会话名，无参数时交互式追问并提供候选补全。
func LoadSession(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /lsess <name>", args, 1) {
		return false
	}
	sessions, listErr := appsess.ListSessions(app.Conf)
	var candidates []string
	if listErr == nil {
		candidates = sessions
	}
	name, err := argOrAsk(args, 0, "name: ", candidates)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	err = appsess.LoadSession(app.Conf, name, app.Sess)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	fmt.Printf("%sLoaded session: %s%s\n", term.Green, name, term.Reset)
	s, err := renderMessages(app.Sess)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	app.Sess.SetSystemMessage(app.Ag.GetSysPrompt())
	fmt.Print("\f\n")                   // 清屏
	fmt.Printf("%s%s\n", s, term.Reset) // 重新打印会话内容
	return false
}

// Undo 处理 /undo：撤销最后一条消息。
func Undo(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /undo", args, 0) {
		return false
	}
	if _, err := app.Sess.Undo(); err != nil { // 先不处理undo前user的content
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	fmt.Printf("%sUndo Complete!%s\n", term.Green, term.Reset)
	return false
}

// RenameSession 处理 /rensess：重命名会话。
// 后置参数为新会话名，无参数时交互式追问。
func RenameSession(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /rensess <newName>", args, 1) {
		return false
	}
	name, err := argOrAsk(args, 0, "new name: ", nil)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	if err := appsess.RenameSession(app.Conf, app.Sess, name); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			app.Sess.Name = name // 重命名后立即保存
			goto T
		}
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
T:
	appsess.SaveSession(app.Conf, app.Sess)
	fmt.Printf("%sRenamed session to: %s%s\n", term.Green, name, term.Reset)
	return false
}

// NewSession 处理 /newsess：创建新会话。
func NewSession(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /newsess", args, 0) {
		return false
	}
	app.Sess = app.Ag.GetInitLLMSession(shellutils.GetDefaultSessionName())
	fmt.Printf("%sNew session created!%s\n", term.Green, term.Reset)
	return false
}

// DebugShowSession 处理 /debugshsess：调试用，打印会话消息摘要。
func DebugShowSession(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /debugshsess", args, 0) {
		return false
	}
	res, err := app.Sess.GetMessageString()
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	fmt.Printf("%sSession:%s\n%+v\n", term.Magenta, term.Reset, res)
	return false
}
