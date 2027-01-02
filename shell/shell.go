package shell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	appagent "qmicode-go/app/agent"
	"qmicode-go/app/appmcp"
	"qmicode-go/app/config"
	appmc "qmicode-go/app/modelconfig"
	"qmicode-go/codelib/agent"
	"qmicode-go/shell/appstate"
	"qmicode-go/shell/command"
	"qmicode-go/shell/term"
	shellutils "qmicode-go/shell/utils"
	"strings"

	"github.com/mattn/go-colorable"
	"github.com/nyaosorg/go-readline-ny"
	"github.com/nyaosorg/go-readline-ny/completion"
	"github.com/nyaosorg/go-readline-ny/keys"
	"github.com/nyaosorg/go-readline-ny/simplehistory"
	xterm "golang.org/x/term"

	appsess "qmicode-go/app/session"
)

func resCallback(s string, t agent.LLMChunkContentType) {
	switch t {
	case agent.ContentReasoning:
		fmt.Printf("%s%s%s", LightGray+Dim, s, Reset)
		return
	case agent.ContentAnswer:
		fmt.Printf("%s%s%s", LightGray+Bold, s, Reset)
		return
	}
}

func premsgCallback(app *appstate.App) agent.PreMsgFilterFuncCallback {
	return func(s string, e error) bool {
		if e != nil {
			fmt.Printf("%s[Error]%s%s\n", Red, e.Error(), Reset)
			return false
		}
		fmt.Printf("%s[Tool Call]%s\n%s%s%s\n", Yellow, Reset, Blue+Bold, s, Reset)
		if app.Safe.NeedConfirm {
			res, err := term.Ask("Confirm Tool Call? (y/n):")
			if err != nil {
				fmt.Printf("%s[Error]%s%s\n", Red, err.Error(), Reset)
				return false
			}
			if res != "y" && res != "Y" {
				fmt.Printf("%sTool Call Cancelled.%s\n", Yellow, Reset)
				return false
			}
		}
		return true
	}
}

func aftermsgCallback(s string, err error) {
	if err != nil {
		fmt.Printf("%s[Error]%s\n%s\n", Red, err.Error(), Reset)
		return
	}
	fmt.Printf("%s[Tool Result]%s%s\n%s%s\n", Green, Reset, Blue, s, Reset)
}

var __history *simplehistory.Container = nil
var __editor *readline.Editor = nil

// GetDefaultEditorAndHistory 创建主编辑器。argCandidates 按命令名提供后置参数补全候选，可为 nil。
func GetDefaultEditorAndHistory(promptWriter func(io.Writer) (int, error), argCandidates func(cmd string) []string) (*readline.Editor, *simplehistory.Container) {
	if __editor == nil {
		__history = simplehistory.New()

		__editor = &readline.Editor{
			PromptWriter: promptWriter,
			Writer:       colorable.NewColorableStdout(),
			History:      __history,
			ResetColor:   Reset,
			DefaultColor: Cyan,
		}

		__editor.BindKey(keys.CtrlI, &completion.CmdCompletionOrList2{
			Delimiter: "&|><;",
			Enclosure: `"'`,
			Postfix:   "",
			Candidates: func(field []string) (forComp []string, forList []string) {
				if len(field) == 0 {
					return nil, nil
				}
				currentInput := field[len(field)-1] // 用户当前正在输入的词

				var candidates []string
				if len(field) >= 2 {
					// 第二级补全：按首个命令名提供后置参数候选，无法提供时不补全。
					if argCandidates != nil {
						candidates = argCandidates(field[0])
					}
				} else {
					candidates = SlashCommandNames
				}

				var matched []string
				for _, c := range candidates {
					if strings.HasPrefix(c, currentInput) {
						matched = append(matched, c)
					}
				}
				return matched, matched
			},
		})
	}

	return __editor, __history
}

func updateCurrentAgent(app *appstate.App, name string) error {
	if name == app.AgentName {
		return nil
	}
	if app.Ag != nil {
		app.Ag.Destroy()
	}
	ag, err := appagent.LoadPathAgent(app.Conf.GetAgentPath(name), name)
	if err != nil {
		return err
	}
	app.Ag = ag
	app.AgentName = name

	return loadMcp(app)
}

func loadMcp(app *appstate.App) error {
	mcpFilePath := app.Conf.GetAgentMcpConfigFilePath(app.AgentName)

	// mcp.yaml 缺失时视为该 Agent 未配置 MCP，直接跳过，
	// 不让“没有 MCP 配置”阻断整个 Agent 的加载。
	if _, statErr := os.Stat(mcpFilePath); errors.Is(statErr, fs.ErrNotExist) {
		return nil
	}

	mcpConfig, err := appmcp.GetMcpListConfigFromFile(mcpFilePath)

	var remoteList []*appmcp.RemoteMcpConfig
	var localList []*appmcp.LocalMcpConfig

	if err != nil {
		fmt.Printf("%sLoad MCP Config Failed: %v%s\n", Red, err, Reset)
		return err
	}

	remoteList = make([]*appmcp.RemoteMcpConfig, len(mcpConfig.Remote))
	for i, v := range mcpConfig.Remote {
		remoteList[i] = &appmcp.RemoteMcpConfig{
			Name:     v.Name,
			Endpoint: v.Endpoint,
			Headers:  v.Headers,
		}
	}

	localList = make([]*appmcp.LocalMcpConfig, len(mcpConfig.Local))
	for i, v := range mcpConfig.Local {
		localList[i] = &appmcp.LocalMcpConfig{
			Name:    v.Name,
			Command: v.Cmd,
			Args:    v.Args,
			Workdir: app.Conf.GetAgentPath(app.AgentName),
		}
	}

	err = appmcp.ConfigAllMcp(context.Background(),
		remoteList, localList, app.Ag,
		func(tp appmcp.McpType, name string) {
			fmt.Printf("%sconnecting to MCP %s (%s).%s\n", Green, name, func(tp appmcp.McpType) string {
				switch tp {
				case appmcp.McpTypeRemote:
					return "Remote"
				case appmcp.McpTypeLocal:
					return "Local"
				default:
					return "Unknown"
				}
			}(tp), Reset)
		})

	if err != nil {
		fmt.Printf("%sFailed to connect to MCP: %v%s\n", Red, err, Reset)
		return err
	}

	return nil
}

func Start(mode appstate.Mode) error {
	// go-ttyadapter 在 ReadLine 时会用 os.Stderr 获取终端尺寸；
	// 非交互环境（管道、重定向、后台执行等）下 stdin 或 stderr 不是终端，
	// 会导致 TUI 初始化持续报错或空转刷屏，这里直接拒绝启动。
	if !xterm.IsTerminal(int(os.Stdin.Fd())) || !xterm.IsTerminal(int(os.Stderr.Fd())) {
		return errors.New("Not a tty. Refuse to start.")
	}

	conf := config.DefaultConfig

	app := &appstate.App{
		Mode: mode,
		Conf: conf,
	}

	var err error
	switch mode {
	case appstate.ModeChatGPT:
		if err := command.SetupChatGPT(app); err != nil {
			return err
		}
	default:
		app.Rt = agent.NewAgentRuntime()
	}

	if err := updateCurrentAgent(app, conf.GeneralAgentName); err != nil {
		return err
	}

	defer app.Ag.Destroy()

	app.Sess = app.Ag.GetInitLLMSession(shellutils.GetDefaultSessionName())

	if mode == appstate.ModeOpenAI {
		app.ModelName, err = appmc.LoadDefaultModel(&app.Model, conf)
		if err != nil {
			fmt.Printf("%sLoad Default Model Failed: %v. Please Set You Model By `/setmodel <name> <BaseURL> <ApiKey> <ModelName>`%s\n", Red, err, Reset)
		}
	}

	err = app.Safe.LoadFromDefault(conf)
	if err != nil {
		fmt.Printf("%sLoad Default Safe Config Failed: %v%s.\n%sReal Environment and Need Confirm Tool Call will be Set.%s\n", Red, err, Reset, Yellow, Reset)
	}

	editor, history := GetDefaultEditorAndHistory(func(w io.Writer) (int, error) {
		if app.Mode == appstate.ModeChatGPT {
			return fmt.Fprintf(w, "\n%s(Agent: %s%s%s, ChatGPT: %s%s%s, Usage: %s%d%s)%s %s> %s", Cyan, Bold, app.AgentName, Reset+Cyan, Bold, app.ModelName, Reset+Cyan, Bold, app.Sess.Usage, Reset+Cyan, Reset, Bold, Reset)
		}
		return fmt.Fprintf(w, "\n%s(Agent: %s%s%s, Model: %s%s%s, Usage: %s%d%s)%s %s> %s", Cyan, Bold, app.AgentName, Reset+Cyan, Bold, app.ModelName, Reset+Cyan, Bold, app.Sess.Usage, Reset+Cyan, Reset, Bold, Reset)
	}, func(cmd string) []string {
		return command.ArgCandidates(app, cmd)
	})

	for !app.ExitRequested {
		prompt, err := editor.ReadLine(context.Background())
		if err != nil {
			fmt.Printf("%sERR=%s%s\n", Red, err.Error(), Reset)
			continue
		}

		history.Add(prompt)

		if !process_special_input(app, prompt) {
			continue
		}

		msg, err := GetMsg(prompt, app.AttachImages)
		if err != nil {
			fmt.Printf("%s[Error]%s%s\n", Red, err.Error(), Reset)
			// 清空图片附件
			app.AttachImages = nil
			continue
		}
		app.Sess.AddMessage(msg)
		app.AttachImages = nil // 清空图片附件

		if err := runAgentLoop(app); err != nil {
			if errors.Is(err, agent.ErrInterrupted) {
				fmt.Printf("\n%s[Interrupted]%s Session saved.%s\n", Yellow, Reset, Reset)
			} else {
				fmt.Printf("%s[Error]%s%s\n", Red, err.Error(), Reset)
			}
		}

		err = appsess.SaveSession(conf, app.Sess)
		if err != nil {
			fmt.Printf("%sSave Session Failed: %v%s\n", Red, err, Reset)
			continue
		}

	}

	return nil
}
