package command

import (
	"fmt"

	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
)

// Exit 处理 /exit 与 /quit。
// 不直接调用 os.Exit，而是置位 app.ExitRequested，由 shell.Start 的循环退出。
func Exit(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /exit", args, 0) {
		return false
	}
	fmt.Printf("%sExiting...%s\n", term.Cyan, term.Reset)
	app.ExitRequested = true
	return false
}
