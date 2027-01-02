package shell

import (
	"errors"
	"strings"
	"unicode"
)

// parseSlashInput 解析斜杠命令输入，返回命令名、后置参数与是否为斜杠命令。
// 输入不以斜杠开头时 isCommand 为 false。引号未闭合时返回错误。
func parseSlashInput(input string) (name string, args []string, isCommand bool, err error) {
	trimmed := strings.TrimSpace(input)
	if !strings.HasPrefix(trimmed, "/") {
		return "", nil, false, nil
	}
	tokens, err := splitCommandTokens(trimmed)
	if err != nil {
		return "", nil, true, err
	}
	if len(tokens) == 0 {
		return "", nil, true, errors.New("empty command")
	}
	return tokens[0], tokens[1:], true, nil
}

// splitCommandTokens 按空白符切分命令输入，单引号与双引号内的空白不作为分隔。
// 反斜杠在引号外和双引号内转义下一个字符，单引号内反斜杠按字面处理。
func splitCommandTokens(input string) ([]string, error) {
	var tokens []string
	var current strings.Builder
	hasToken := false
	inSingle := false
	inDouble := false

	flush := func() {
		if hasToken {
			tokens = append(tokens, current.String())
			current.Reset()
			hasToken = false
		}
	}

	for i := 0; i < len(input); i++ {
		c := input[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
				continue
			}
			current.WriteByte(c)
			hasToken = true
		case inDouble:
			if c == '"' {
				inDouble = false
				continue
			}
			if c == '\\' && i+1 < len(input) {
				i++
				current.WriteByte(input[i])
				hasToken = true
				continue
			}
			current.WriteByte(c)
			hasToken = true
		case c == '\'':
			inSingle = true
			hasToken = true
		case c == '"':
			inDouble = true
			hasToken = true
		case c == '\\' && i+1 < len(input):
			i++
			current.WriteByte(input[i])
			hasToken = true
		case unicode.IsSpace(rune(c)):
			flush()
		default:
			current.WriteByte(c)
			hasToken = true
		}
	}

	if inSingle || inDouble {
		return nil, errors.New("unterminated quote in command input")
	}
	flush()
	return tokens, nil
}
