package command

import (
	"fmt"

	"qmicode-go/codelib/agent"
	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
)

// SetRuntime 处理 /setrt。
// 后置参数接受 openai 或 responses，无参数时交互式追问。
func SetRuntime(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /setrt <openai|responses>", args, 1) {
		return false
	}
	runtimeName, err := argOrAsk(args, 0, "name (openai/responses): ", nil)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	switch runtimeName {
	case "openai":
		app.Rt = &agent.OpenAIRuntime{}
		fmt.Printf("%sUsing OpenAI runtime%s\n", term.Green, term.Reset)
		return false
	case "responses":
		app.Rt = &agent.OpenAIResponsesRuntime{}
		fmt.Printf("%sUsing OpenAI responses runtime%s\n", term.Green, term.Reset)
		return false
	default:
		fmt.Printf("%sInvalid input%s\n", term.Red, term.Reset)
		return false
	}
}
