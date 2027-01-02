package command

import (
	"fmt"

	appmc "qmicode-go/app/modelconfig"
	appsess "qmicode-go/app/session"
	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
)

// argOrAsk 按索引从后置参数中取值，参数缺失时交互式追问。
// candidates 为 nil 时使用普通 Ask，否则使用带候选补全的 AskWithCandidates。
func argOrAsk(args []string, index int, prompt string, candidates []string) (string, error) {
	if index < len(args) {
		return args[index], nil
	}
	if candidates != nil {
		return term.AskWithCandidates(prompt, candidates)
	}
	return term.Ask(prompt)
}

// rejectTooManyArgs 检查参数个数是否超过上限，超限时打印用法并返回 true。
// usage 是完整的用法行，例如 "Usage: /lmodel <name>"。
func rejectTooManyArgs(usage string, args []string, max int) bool {
	if len(args) <= max {
		return false
	}
	fmt.Printf("%s%s%s\n", term.Red, usage, term.Reset)
	return true
}

// ArgCandidates 返回指定命令后置参数的补全候选，无法提供时返回 nil。
// ChatGPT 模式下的 /lmodel 与 /rmmodel 不请求远端模型列表，避免补全产生网络延迟。
func ArgCandidates(app *appstate.App, cmd string) []string {
	switch cmd {
	case "/lagent":
		names, err := app.Conf.ListAgents()
		if err != nil {
			return nil
		}
		return names
	case "/lsess":
		names, err := appsess.ListSessions(app.Conf)
		if err != nil {
			return nil
		}
		return names
	case "/lmodel", "/rmmodel":
		if app.Mode == appstate.ModeChatGPT {
			return nil
		}
		names, err := appmc.ListModel(app.Conf)
		if err != nil {
			return nil
		}
		return names
	default:
		return nil
	}
}
