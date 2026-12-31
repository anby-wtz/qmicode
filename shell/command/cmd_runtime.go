package command

import (
	"fmt"
	"qmicode-go/codelib/agent"
	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
)

// SetRuntime处理/setrt
func SetRuntime(app *appstate.App) bool {
	runtimeName, err := term.Ask("name (openai/responses): ")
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
