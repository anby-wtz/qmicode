package command

import (
	"fmt"

	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
)

// ListAgent 处理 /lsagent：列出全部 Agent，并标记当前使用的那个。
func ListAgent(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /lsagent", args, 0) {
		return false
	}
	names, err := app.Conf.ListAgents()
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	fmt.Print(term.Yellow)
	for i := range names {
		fmt.Print(names[i])
		if names[i] == app.AgentName {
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

// LoadAgent 处理 /lagent：按名切换 Agent。
// 后置参数为 Agent 名，无参数时交互式追问并提供候选补全。
func LoadAgent(app *appstate.App, reload func(name string) error, args []string) bool {
	if rejectTooManyArgs("Usage: /lagent <name>", args, 1) {
		return false
	}
	agents, listErr := app.Conf.ListAgents()
	var candidates []string
	if listErr == nil {
		candidates = agents
	}
	name, err := argOrAsk(args, 0, "name: ", candidates)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	err = reload(name)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	app.Sess.SetSystemMessage(app.Ag.GetSysPrompt())
	return false
}
