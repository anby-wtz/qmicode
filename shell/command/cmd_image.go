package command

import (
	"fmt"

	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
)

// AttachImage 处理 /attimg：为下一条消息附加图片。
// 后置参数接受一个或多个路径并全部追加，无参数时交互式追问单个路径。
func AttachImage(app *appstate.App, args []string) bool {
	paths := args
	if len(paths) == 0 {
		path, err := term.Ask("path: ")
		if err != nil {
			fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
			return false
		}
		paths = []string{path}
	}
	for _, path := range paths {
		if path == "" {
			fmt.Printf("%sError: image path must not be empty%s\n", term.Red, term.Reset)
			return false
		}
	}
	app.AttachImages = append(app.AttachImages, paths...)
	fmt.Printf("%sAttach Complete!%s\n", term.Green, term.Reset)
	return false
}
