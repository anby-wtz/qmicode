package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/riywo/loginshell"
)

const programName = "qmicode"

// shellConfig 记录某个 shell 的初始化文件和补全激活行。
type shellConfig struct {
	name           string
	initFile       string
	activationLine string
}

func detectShell() (string, error) {
	shellPath, err := loginshell.Shell()
	if err != nil {
		return "", fmt.Errorf("failed to detect login shell: %w", err)
	}
	return filepath.Base(shellPath), nil
}

func lookupShellConfig(appName, shellName string) (shellConfig, error) {
	switch shellName {
	case "bash":
		home, err := os.UserHomeDir()
		if err != nil {
			return shellConfig{}, fmt.Errorf("failed to determine home directory: %w", err)
		}
		return shellConfig{
			name:           "bash",
			initFile:       filepath.Join(home, ".bashrc"),
			activationLine: fmt.Sprintf("source <(%s completion -c bash)", appName),
		}, nil
	case "zsh":
		home, err := os.UserHomeDir()
		if err != nil {
			return shellConfig{}, fmt.Errorf("failed to determine home directory: %w", err)
		}
		return shellConfig{
			name:           "zsh",
			initFile:       filepath.Join(home, ".zshrc"),
			activationLine: fmt.Sprintf("source <(%s completion -c zsh)", appName),
		}, nil
	case "fish":
		configDir, err := os.UserConfigDir()
		if err != nil {
			return shellConfig{}, fmt.Errorf("failed to determine config directory: %w", err)
		}
		return shellConfig{
			name:           "fish",
			initFile:       filepath.Join(configDir, "fish", "config.fish"),
			activationLine: fmt.Sprintf("%s completion -c fish | source", appName),
		}, nil
	default:
		return shellConfig{}, fmt.Errorf("unsupported shell %q for tab completion", shellName)
	}
}

// installCompletionRegistration 把激活行追加到初始化文件中，已存在时返回 already 为 true。
func installCompletionRegistration(appName, shellName string) (already bool, err error) {
	cfg, err := lookupShellConfig(appName, shellName)
	if err != nil {
		return false, err
	}

	content, readErr := os.ReadFile(cfg.initFile)
	switch {
	case readErr == nil:
		for _, line := range strings.Split(string(content), "\n") {
			if strings.TrimSpace(line) == cfg.activationLine {
				return true, nil
			}
		}
	case errors.Is(readErr, os.ErrNotExist):
		content = nil
	default:
		return false, fmt.Errorf("failed to read %s: %w", cfg.initFile, readErr)
	}

	if err := os.MkdirAll(filepath.Dir(cfg.initFile), 0o755); err != nil {
		return false, fmt.Errorf("failed to create directory for %s: %w", cfg.initFile, err)
	}
	file, err := os.OpenFile(cfg.initFile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return false, fmt.Errorf("failed to open %s: %w", cfg.initFile, err)
	}
	defer file.Close()

	if len(content) > 0 && !strings.HasSuffix(string(content), "\n") {
		if _, err := file.WriteString("\n"); err != nil {
			return false, fmt.Errorf("failed to write to %s: %w", cfg.initFile, err)
		}
	}
	if _, err := file.WriteString(cfg.activationLine + "\n"); err != nil {
		return false, fmt.Errorf("failed to write to %s: %w", cfg.initFile, err)
	}
	return false, nil
}

// autoRegisterCompletions 为登录 shell 自动注册补全，失败只警告，不影响安装。
func autoRegisterCompletions() {
	shellName, err := detectShell()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: skipped tab completion registration: %v\n", err)
		return
	}
	already, err := installCompletionRegistration(programName, shellName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: skipped tab completion registration for %s: %v\n", shellName, err)
		return
	}
	if already {
		fmt.Printf("Tab completion is already registered for %s.\n", shellName)
	} else {
		fmt.Printf("Tab completion registered for %s. Start a new shell to activate it.\n", shellName)
	}
}
