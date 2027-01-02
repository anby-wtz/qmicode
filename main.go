package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	chatgpt "qmicode-go/app/chatgpt_runtime"
	"qmicode-go/app/config"
	"qmicode-go/codelib"
	"qmicode-go/gui"
	"qmicode-go/shell"
	"qmicode-go/shell/appstate"
	"qmicode-go/stat"

	"github.com/alecthomas/kong"
	kongcompletion "github.com/jotaen/kong-completion"
	"github.com/otiai10/copy"
)

type CLI struct {
	Version kong.VersionFlag `help:"Print version and exit."`

	Shell      ShellCmd      `cmd:"" default:"1" help:"Start the shell in OpenAI mode."`
	ChatGPT    ChatGPTCmd    `cmd:"" name:"chatgpt" aliases:"codex" help:"Start the shell in ChatGPT mode."`
	Install    InstallCmd    `cmd:"" help:"Install the general agent."`
	GUI        GUICmd        `cmd:"" help:"Start the graphical interface."`
	OAuth      OAuthCmd      `cmd:"" name:"oauth" help:"Sign in with a provider."`
	Stat       StatCmd       `cmd:"" help:"Show token usage statistics for all sessions."`
	Completion CompletionCmd `cmd:"" help:"Outputs shell code for initialising tab completions"`
}

type ShellCmd struct{}

func (*ShellCmd) Run() error {
	return runShell(appstate.ModeOpenAI)
}

type ChatGPTCmd struct{}

func (*ChatGPTCmd) Run() error {
	return runShell(appstate.ModeChatGPT)
}

type InstallCmd struct{}

func (*InstallCmd) Run() error {
	config.DefaultConfig.Init()
	generalAgentPath := config.DefaultConfig.GetAgentPath(config.DefaultConfig.GeneralAgentName)
	if err := copy.Copy("./general-agent", generalAgentPath); err != nil {
		return fmt.Errorf("failed to copy general-agent: %w", err)
	}
	if err := config.EnsureMcpConfig(generalAgentPath); err != nil {
		return fmt.Errorf("failed to create mcp config: %w", err)
	}
	autoRegisterCompletions()
	fmt.Println("Install qmicode successfully!")
	return nil
}

// CompletionCmd 在 kong-completion 的命令上增加自动写入初始化文件的选项。
type CompletionCmd struct {
	kongcompletion.Completion
	Install bool `short:"i" name:"install" help:"Write the activation command to your shell init file instead of printing it."`
}

func (c *CompletionCmd) Run(ctx *kong.Context) error {
	if !c.Install {
		return c.Completion.Run(ctx)
	}
	shellName := c.Shell
	if shellName == "" {
		detected, err := detectShell()
		if err != nil {
			return err
		}
		shellName = detected
	}
	already, err := installCompletionRegistration(ctx.Model.Name, shellName)
	if err != nil {
		return fmt.Errorf("failed to write completion activation: %w", err)
	}
	if already {
		fmt.Printf("Tab completion is already registered for %s.\n", shellName)
		return nil
	}
	fmt.Printf("Tab completion registered for %s. Start a new shell or source your init file to activate it.\n", shellName)
	return nil
}

type GUICmd struct{}

func (*GUICmd) Run() error {
	gui.Start()
	return nil
}

type OAuthCmd struct {
	Provider string `arg:"" enum:"chatgpt" help:"Provider to sign in with."`
}

func (o *OAuthCmd) Run() error {
	switch o.Provider {
	case "chatgpt":
		err := chatgpt.OAuth(context.Background(), func(url string) error {
			fmt.Printf("Please open the following URL in your browser:\n%s\n", url)
			return nil
		})
		if err != nil {
			return fmt.Errorf("failed to authenticate with ChatGPT: %w", err)
		}
		fmt.Println("Authenticated with ChatGPT.")
		return nil
	default:
		return fmt.Errorf("unknown provider: %s", o.Provider)
	}
}

type StatCmd struct {
	From time.Time `arg:"" optional:"" format:"2006-01-02" placeholder:"YYYY-MM-DD" help:"Only count messages on or after this date (YYYY-MM-DD)."`
}

func (c *StatCmd) Run() error {
	var fromUnix int64
	if !c.From.IsZero() {
		fromUnix = c.From.Unix()
	}
	s, err := stat.Stat(config.DefaultConfig, fromUnix)
	if err != nil {
		return fmt.Errorf("failed to make statistics: %w", err)
	}
	fmt.Print(s)
	return nil
}

func main() {
	var cli CLI
	parser := kong.Must(&cli,
		kong.Name(programName),
		kong.Description("A lightweight general-purpose agent framework."),
		kong.Vars{"version": codelib.Version},
		kong.ShortUsageOnError(),
	)
	// 先拦截补全请求，再解析参数，使候选由 Kong 模型动态生成。
	kongcompletion.Register(parser)
	ctx, err := parser.Parse(os.Args[1:])
	parser.FatalIfErrorf(err)
	if err := ctx.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runShell(mode appstate.Mode) error {
	if err := shell.Start(mode); err != nil {
		if errors.Is(err, chatgpt.ErrNotSignedIn) {
			return fmt.Errorf("%w\nRun `qmicode oauth chatgpt` to sign in first.", err)
		}
		return err
	}
	return nil
}
