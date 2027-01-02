package command

import (
	"fmt"
	"strings"

	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
)

// SetSafe 处理 /setsafe：设置执行工具调用前是否需要确认，并持久化。
// 后置参数接受 y、yes、n、no（不区分大小写），无参数时交互式追问。
func SetSafe(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /setsafe <y|n>", args, 1) {
		return false
	}
	confirmToolCall, err := argOrAsk(args, 0, "Do you want confirm every tool call before execute? (y/n): ", nil)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	switch strings.ToLower(strings.TrimSpace(confirmToolCall)) {
	case "y", "yes":
		app.Safe.NeedConfirm = true
		app.Safe.SaveToDefault(app.Conf)
		fmt.Printf("%sSet to confirm tool call%s\n", term.Green, term.Reset)
		return false
	case "n", "no":
		app.Safe.NeedConfirm = false
		app.Safe.SaveToDefault(app.Conf)
		fmt.Printf("%sSet to not confirm tool call%s\n", term.Green, term.Reset)
		return false
	}
	fmt.Printf("%sInvalid input%s\n", term.Red, term.Reset)
	return false
}

// ShowSafe 处理 /shsafe：显示当前安全配置。
func ShowSafe(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /shsafe", args, 0) {
		return false
	}
	fmt.Printf("%sNeedConfirm: %t%s\n", term.Yellow, app.Safe.NeedConfirm, term.Reset)
	return false
}
