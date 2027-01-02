package command

import (
	"fmt"

	appmc "qmicode-go/app/modelconfig"
	"qmicode-go/shell/appstate"
	"qmicode-go/shell/term"
)

// SetModel 处理 /setmodel：录入新模型并保存，同时设为默认。
// 后置参数按追问顺序排列为 name、BaseURL、ApiKey、ModelName；
// 只提供前若干个参数时，缺失的尾部字段依次交互式追问。
func SetModel(app *appstate.App, args []string) bool {
	if app.Mode == appstate.ModeChatGPT {
		fmt.Printf("%sChatGPT 模式下模型只能来自远端列表，请使用 /lmodel%s\n", term.Yellow, term.Reset)
		return false
	}
	if rejectTooManyArgs("Usage: /setmodel <name> <BaseURL> <ApiKey> <ModelName>", args, 4) {
		return false
	}

	name, err := argOrAsk(args, 0, "name: ", nil)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	baseURL, err := argOrAsk(args, 1, "BaseURL: ", nil)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	apiKey, err := argOrAsk(args, 2, "ApiKey: ", nil)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	modelName, err := argOrAsk(args, 3, "ModelName: ", nil)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	app.Model.BaseURL = baseURL
	app.Model.ApiKey = apiKey
	app.Model.Model = modelName

	err = appmc.Save(&app.Model, app.Conf, name)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}

	app.ModelName = name

	// set model to default
	err = appmc.SetModelToDefault(app.Conf, name)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}

	return false
}

// LoadModel 处理 /lmodel：按名加载已有模型并设为默认。
// 后置参数为模型名，无参数时交互式追问并提供候选补全。
func LoadModel(app *appstate.App, args []string) bool {
	if app.Mode == appstate.ModeChatGPT {
		return LoadChatGPTModel(app, args)
	}
	if rejectTooManyArgs("Usage: /lmodel <name>", args, 1) {
		return false
	}

	models, listErr := appmc.ListModel(app.Conf)
	var candidates []string
	if listErr == nil {
		candidates = models
	}
	name, err := argOrAsk(args, 0, "name: ", candidates)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	err = appmc.Load(&app.Model, app.Conf, name)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	app.ModelName = name

	// set model to default
	err = appmc.SetModelToDefault(app.Conf, name)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	return false
}

// ListModel 处理 /lsmodel：列出全部已保存模型。
func ListModel(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /lsmodel", args, 0) {
		return false
	}
	if app.Mode == appstate.ModeChatGPT {
		fmt.Printf("%sChatGPT 模式无本地模型，可用模型由远端列出，请使用 /lmodel%s\n", term.Yellow, term.Reset)
		return false
	}

	names, err := appmc.ListModel(app.Conf)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	fmt.Print(term.Yellow)
	for i := range names {
		fmt.Println(names[i])
	}
	fmt.Print(term.Reset)
	return false
}

// RemoveModel 处理 /rmmodel：删除模型，并自动切换到列表中的第一个模型。
// 后置参数为模型名，无参数时交互式追问。
func RemoveModel(app *appstate.App, args []string) bool {
	if app.Mode == appstate.ModeChatGPT {
		fmt.Printf("%sChatGPT 模式无本地模型，请使用 /lmodel 切换模型%s\n", term.Yellow, term.Reset)
		return false
	}
	if rejectTooManyArgs("Usage: /rmmodel <name>", args, 1) {
		return false
	}

	name, err := argOrAsk(args, 0, "name: ", nil)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	err = appmc.RemoveModel(app.Conf, name)
	if err != nil {
		fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
		return false
	}
	// 自动切换到模型列表的第一个模型
	models, err := appmc.ListModel(app.Conf)
	if err != nil {
		// 警告：无法自动切换模型
		fmt.Printf("%sWarning: Cannot auto switch model%s\n", term.Yellow, term.Reset)
		return false
	}
	if len(models) > 0 {
		err = appmc.Load(&app.Model, app.Conf, models[0])
		if err != nil {
			fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
			return false
		}
		app.ModelName = models[0]
		err = appmc.SetModelToDefault(app.Conf, models[0])
		if err != nil {
			fmt.Printf("%sError: %s%s\n", term.Red, err.Error(), term.Reset)
			return false
		}
	}
	return false
}

// ShowModel 处理 /shmodel：显示当前模型信息。
func ShowModel(app *appstate.App, args []string) bool {
	if rejectTooManyArgs("Usage: /shmodel", args, 0) {
		return false
	}
	if app.Mode == appstate.ModeChatGPT {
		return ShowChatGPTModel(app, args)
	}

	fmt.Printf("%sBaseURL: %s\nModelName: %s%s\n", term.Yellow, app.Model.BaseURL, app.Model.Model, term.Reset)
	return false
}
