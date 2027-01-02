package shell

import (
	"fmt"

	"qmicode-go/shell/appstate"
	"qmicode-go/shell/command"
	"qmicode-go/shell/term"
)

// SlashCommandNames 是首级补全使用的斜杠命令列表，顺序即显示顺序。
// /debugshsess 为调试命令，不进入首级补全，但仍可直接执行。
var SlashCommandNames = []string{
	"/exit",
	"/quit",
	"/setmodel",
	"/lmodel",
	"/lsmodel",
	"/rmmodel",
	"/shmodel",
	"/setsafe",
	"/shsafe",
	"/compact",
	"/shsess",
	"/lssess",
	"/lsess",
	"/rensess",
	"/newsess",
	"/lagent",
	"/lsagent",
	"/undo",
	"/setrt",
	"/attimg",
}

const debugShowSessionCommand = "/debugshsess"

// process_special_input 只负责把输入分派给 command 包中对应的处理函数。
// 返回 true 表示不是命令、应按普通对话继续处理。
func process_special_input(app *appstate.App, input string) bool {
	name, args, isCommand, err := parseSlashInput(input)
	if !isCommand {
		return true
	}
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}

	switch name {
	case "/exit", "/quit":
		return command.Exit(app, args)

	case "/setmodel":
		return command.SetModel(app, args)

	case "/lmodel":
		return command.LoadModel(app, args)

	case "/lsmodel":
		return command.ListModel(app, args)

	case "/rmmodel":
		return command.RemoveModel(app, args)

	case "/shmodel":
		return command.ShowModel(app, args)

	case "/setsafe":
		return command.SetSafe(app, args)

	case "/shsafe":
		return command.ShowSafe(app, args)

	case "/compact":
		return command.Compact(app, resCallback, args)

	case "/shsess":
		return command.ShowSession(app, args)

	case "/lssess":
		return command.ListSession(app, args)

	case "/lsess":
		return command.LoadSession(app, args)

	case "/rensess":
		return command.RenameSession(app, args)

	case "/newsess":
		return command.NewSession(app, args)

	case "/lagent":
		return command.LoadAgent(app, func(name string) error {
			return updateCurrentAgent(app, name)
		}, args)

	case "/lsagent":
		return command.ListAgent(app, args)

	case "/undo":
		return command.Undo(app, args)

	case "/setrt":
		return command.SetRuntime(app, args)

	case "/attimg":
		return command.AttachImage(app, args)

	case debugShowSessionCommand:
		return command.DebugShowSession(app, args)
	}

	fmt.Printf("%sUnknown Command%s\n", term.Red, term.Reset)
	return false
}
