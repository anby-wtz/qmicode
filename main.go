package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	chatgpt "qmicode-go/app/chatgpt_runtime"
	"qmicode-go/app/config"
	"qmicode-go/gui"
	"qmicode-go/shell"
	"qmicode-go/shell/appstate"
	"qmicode-go/stat"
	"time"

	"github.com/otiai10/copy"
)

const helpStr = `Usage: qmicode [shell|chatgpt|codex|oauth|install|gui|stat|help]`

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "install":
			config.DefaultConfig.Init()
			generalAgentPath := config.DefaultConfig.GetAgentPath(config.DefaultConfig.GeneralAgentName)
			err := copy.Copy("./general-agent", generalAgentPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Failed to copy general-agent: %s", err.Error())
				os.Exit(1)
			}
			if err := config.EnsureMcpConfig(generalAgentPath); err != nil {
				fmt.Fprintf(os.Stderr, "Failed to create mcp config: %s\n", err.Error())
				os.Exit(1)
			}
			fmt.Printf("Install qmicode successfully!\n")
			os.Exit(0)
		case "shell":
			runShell(appstate.ModeOpenAI)
		case "chatgpt", "codex":
			runShell(appstate.ModeChatGPT)
		case "gui":
			gui.Start()
			return
		case "oauth":
			runOAuth()
		case "stat":
			var s stat.QmiCodeStat
			var err error
			if len(os.Args) > 2 {
				from, e := time.Parse("2006-01-02", os.Args[2])
				if e != nil {
					fmt.Fprintf(os.Stderr, "Failed to parse time: %s\n", e.Error())
				}
				s, err = stat.Stat(config.DefaultConfig, from.Unix())
			} else {
				s, err = stat.Stat(config.DefaultConfig, 0)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "Failed to make statistics: %s\n", err.Error())
				os.Exit(1)
			}
			fmt.Print(s)
			os.Exit(0)
		case "help":
			fmt.Println(helpStr)
			os.Exit(0)
		default:
			fmt.Printf("Unknown command: %s\n", os.Args[1])
			fmt.Println(helpStr)
			os.Exit(1)
		}
	}
	runShell(appstate.ModeOpenAI)
}

func runShell(mode appstate.Mode) {
	if err := shell.Start(mode); err != nil {
		if errors.Is(err, chatgpt.ErrNotSignedIn) {
			fmt.Fprintf(os.Stderr, "Failed: %s\nRun `qmicode oauth chatgpt` to sign in first.\n", err.Error())
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "Failed: %s\n", err.Error())
		os.Exit(1)
	}
	os.Exit(0)
}

func runOAuth() {
	if len(os.Args) < 3 {
		fmt.Println("Usage: qmicode oauth <provider>")
		os.Exit(1)
	}

	switch os.Args[2] {
	case "chatgpt":
		err := chatgpt.OAuth(context.Background(), func(url string) error {
			fmt.Printf("Please open the following URL in your browser:\n%s\n", url)
			return nil
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to authenticate with ChatGPT: %s\n", err.Error())
			os.Exit(1)
		}
		fmt.Println("Authenticated with ChatGPT.")
		os.Exit(0)
	default:
		fmt.Printf("Unknown provider: %s\n", os.Args[2])
		os.Exit(1)
	}
}
