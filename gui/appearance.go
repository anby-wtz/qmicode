package gui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	appconfig "qmicode-go/app/config"

	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/gtk"
	"go.yaml.in/yaml/v3"
)

const (
	guiConfigFileName = "config_gui.yaml"
	defaultFontSize   = float32(16)
	minFontSize       = float32(10)
	maxFontSize       = float32(32)

	fontOptionDefault = "系统默认字体"
	themeModeLight    = "light"
	themeModeDark     = "dark"
	themeModeSystem   = "system"
)

type guiSettings struct {
	FontFamily string  `yaml:"font_family,omitempty"`
	FontSize   float32 `yaml:"font_size"`
	ThemeMode  string  `yaml:"theme_mode,omitempty"`
	Language   string  `yaml:"language,omitempty"`
}

func defaultGUISettings() guiSettings {
	return guiSettings{
		FontSize:  defaultFontSize,
		ThemeMode: themeModeLight,
		Language:  languageChinese,
	}
}

func guiSettingsPath() string {
	return filepath.Join(appconfig.DefaultConfig.WorkDir, guiConfigFileName)
}

// normalizeGUISettings 在读取失败或字段非法时回退到默认值并补齐缺省字段。
func normalizeGUISettings(settings guiSettings) guiSettings {
	if settings.FontSize == 0 || math.IsNaN(float64(settings.FontSize)) || math.IsInf(float64(settings.FontSize), 0) ||
		settings.FontSize < minFontSize || settings.FontSize > maxFontSize {
		settings.FontSize = defaultFontSize
	}
	if !validThemeMode(settings.ThemeMode) {
		settings.ThemeMode = themeModeLight
	}
	if !validLanguage(settings.Language) {
		settings.Language = languageChinese
	}
	return settings
}

func loadGUISettings() (guiSettings, error) {
	settings := defaultGUISettings()
	data, err := os.ReadFile(guiSettingsPath())
	if os.IsNotExist(err) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	if err := yaml.Unmarshal(data, &settings); err != nil {
		return defaultGUISettings(), fmt.Errorf("解析 GUI 设置失败：%w", err)
	}
	if settings.FontSize == 0 {
		settings.FontSize = defaultFontSize
	}
	if math.IsNaN(float64(settings.FontSize)) || math.IsInf(float64(settings.FontSize), 0) || settings.FontSize < minFontSize || settings.FontSize > maxFontSize {
		return defaultGUISettings(), fmt.Errorf("GUI 字号必须在 %.0f 到 %.0f 之间", minFontSize, maxFontSize)
	}
	if settings.ThemeMode == "" {
		settings.ThemeMode = themeModeLight
	}
	if !validThemeMode(settings.ThemeMode) {
		return defaultGUISettings(), fmt.Errorf("未知 GUI 主题模式 %q", settings.ThemeMode)
	}
	if settings.Language == "" {
		settings.Language = languageChinese
	}
	if !validLanguage(settings.Language) {
		return defaultGUISettings(), fmt.Errorf("未知 GUI 语言 %q", settings.Language)
	}
	return settings, nil
}

func saveGUISettings(settings guiSettings) error {
	if math.IsNaN(float64(settings.FontSize)) || math.IsInf(float64(settings.FontSize), 0) || settings.FontSize < minFontSize || settings.FontSize > maxFontSize {
		return fmt.Errorf("GUI 字号必须在 %.0f 到 %.0f 之间", minFontSize, maxFontSize)
	}
	if !validThemeMode(settings.ThemeMode) {
		return fmt.Errorf("未知 GUI 主题模式 %q", settings.ThemeMode)
	}
	if !validLanguage(settings.Language) {
		return fmt.Errorf("未知 GUI 语言 %q", settings.Language)
	}
	data, err := yaml.Marshal(settings)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(appconfig.DefaultConfig.WorkDir, 0755); err != nil {
		return err
	}
	return os.WriteFile(guiSettingsPath(), data, 0644)
}

func validThemeMode(mode string) bool {
	return mode == themeModeLight || mode == themeModeDark || mode == themeModeSystem
}

func validLanguage(language string) bool {
	return language == languageChinese || language == languageEnglish
}

// installedFont 是系统字体族及是否等宽。
type installedFont struct {
	Family      string
	IsMonospace bool
}

var fontCatalogState struct {
	once     sync.Once
	fonts    []installedFont
	byFamily map[string]installedFont
	err      error
}

// installedSystemFonts 通过 Pango 查询系统已安装字体列表，结果只查询一次。
func installedSystemFonts() ([]installedFont, error) {
	fontCatalogState.once.Do(func() {
		families, err := systemFontFamilies()
		if err != nil {
			fontCatalogState.err = err
			return
		}
		byFamily := make(map[string]installedFont, len(families))
		fonts := make([]installedFont, 0, len(families))
		for _, family := range families {
			record := installedFont{Family: family}
			byFamily[family] = record
			fonts = append(fonts, record)
		}
		sort.Slice(fonts, func(i, j int) bool { return fonts[i].Family < fonts[j].Family })
		fontCatalogState.fonts = fonts
		fontCatalogState.byFamily = byFamily
	})
	return fontCatalogState.fonts, fontCatalogState.err
}

// buildThemeCSS 拼出当前主题的 CSS。mode 决定配色，字体族和字号按 Pango 的
// 点值换算：GTK 的 pt 与 Pango 的 point size 一致，直接使用设置值。
func buildThemeCSS(settings guiSettings) string {
	var builder strings.Builder
	builder.WriteString(themeCSS(settings.ThemeMode))

	family := ""
	if settings.FontFamily != "" {
		family = settings.FontFamily
	}
	size := settings.FontSize
	if size <= 0 {
		size = defaultFontSize
	}
	if family != "" {
		fmt.Fprintf(&builder, "\n* { font-family: \"%s\"; }\n", escapeCSSString(family))
	}
	fmt.Fprintf(&builder, "window, label, button, entry, textview, combobox, scale, checkbutton { font-size: %.0fpt; }\n", size)
	if family != "" {
		fmt.Fprintf(&builder, "textview text, entry { font-family: \"%s\"; }\n", escapeCSSString(family))
	}
	return builder.String()
}

// escapeCSSString 转义 CSS 字符串中的双引号和反斜杠。
func escapeCSSString(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return replacer.Replace(value)
}

// themeCSS 返回当前主题模式使用的 DSH 调色板样式。
// 跟随系统时按当前 GTK 主题的明暗检测结果选择浅色或深色。
func themeCSS(mode string) string {
	if mode == themeModeSystem {
		mode = detectSystemThemeMode()
	}
	if mode == themeModeDark {
		return paletteCSS(darkPalette())
	}
	return paletteCSS(lightPalette())
}

// detectSystemThemeMode 读取桌面主题偏好，无法判断时返回浅色。
func detectSystemThemeMode() string {
	settings, err := gtk.SettingsGetDefault()
	if err != nil || settings == nil {
		return themeModeLight
	}
	name, _ := settings.GetProperty("gtk-theme-name")
	if name != nil {
		lowered := strings.ToLower(fmt.Sprintf("%v", name))
		if strings.Contains(lowered, "dark") {
			return themeModeDark
		}
	}
	if prefer, _ := settings.GetProperty("gtk-application-prefer-dark-theme"); prefer != nil {
		if value, ok := prefer.(bool); ok && value {
			return themeModeDark
		}
	}
	return themeModeLight
}

// applyAppearance 依据当前设置重建 CSS 并安装为屏幕级样式。
func (g *desktopUI) applyAppearance() error {
	settings := g.guiSettings
	if math.IsNaN(float64(settings.FontSize)) || math.IsInf(float64(settings.FontSize), 0) || settings.FontSize < minFontSize || settings.FontSize > maxFontSize {
		return fmt.Errorf("GUI 字号必须在 %.0f 到 %.0f 之间", minFontSize, maxFontSize)
	}
	if !validThemeMode(settings.ThemeMode) {
		return fmt.Errorf("未知 GUI 主题模式 %q", settings.ThemeMode)
	}
	if settings.FontFamily != "" {
		fonts, err := installedSystemFonts()
		if err != nil {
			return fmt.Errorf("读取系统字体列表失败：%w", err)
		}
		if resolved, found := resolveFontFamily(fonts, settings.FontFamily); found {
			settings.FontFamily = resolved
			g.guiSettings.FontFamily = resolved
		} else {
			return fmt.Errorf("系统中未找到字体 %q", settings.FontFamily)
		}
	}

	screen, err := gdk.ScreenGetDefault()
	if err != nil {
		return err
	}
	provider, err := gtk.CssProviderNew()
	if err != nil {
		return err
	}
	if err := provider.LoadFromData(buildThemeCSS(settings)); err != nil {
		return err
	}
	if g.cssProvider != nil {
		gtk.RemoveProviderForScreen(screen, g.cssProvider)
	}
	gtk.AddProviderForScreen(screen, provider, uint(gtk.STYLE_PROVIDER_PRIORITY_USER))
	g.cssProvider = provider
	return nil
}

// normalizeFontName 把字体名按大小写和空白归一化，用于和旧配置里的写法兼容。
func normalizeFontName(family string) string {
	var builder strings.Builder
	for _, r := range family {
		if r == ' ' || r == '\t' || r == '_' || r == '-' {
			continue
		}
		builder.WriteRune(r)
	}
	return strings.ToLower(builder.String())
}

// resolveFontFamily 在已安装字体中查找与配置值对应的字体族。
// 先做精确匹配，再按归一化名称匹配，兼容旧配置里的大小写和空格差异。
func resolveFontFamily(catalog []installedFont, family string) (string, bool) {
	for _, installed := range catalog {
		if installed.Family == family {
			return installed.Family, true
		}
	}
	normalized := normalizeFontName(family)
	for _, installed := range catalog {
		if normalizeFontName(installed.Family) == normalized {
			return installed.Family, true
		}
	}
	return "", false
}

// displayFontFamily 把字体族名显示为更友好的大小写形式。
func displayFontFamily(family string) string {
	words := strings.Fields(family)
	for i, word := range words {
		runes := []rune(word)
		if len(runes) == 0 {
			continue
		}
		if len(runes) <= 3 {
			words[i] = strings.ToUpper(word)
			continue
		}
		runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

func themeModeOption(mode string, g *desktopUI) string {
	switch mode {
	case themeModeDark:
		return g.tr("深色")
	case themeModeSystem:
		return g.tr("跟随系统")
	default:
		return g.tr("浅色")
	}
}

func themeModeValue(option string, g *desktopUI) string {
	switch option {
	case g.tr("深色"):
		return themeModeDark
	case g.tr("跟随系统"):
		return themeModeSystem
	default:
		return themeModeLight
	}
}

func (g *desktopUI) openSettings() {
	if g.settingsWindow != nil {
		g.settingsWindow.Present()
		return
	}
	settingsWindow, err := gtk.WindowNew(gtk.WINDOW_TOPLEVEL)
	mustOK(err)
	settingsWindow.SetTitle(g.tr("GUI 设置"))
	settingsWindow.SetDefaultSize(640, 400)
	settingsWindow.SetTransientFor(g.window)
	settingsWindow.SetDestroyWithParent(true)
	settingsWindow.Connect("delete-event", func(*gtk.Window, *gdk.Event) bool {
		g.settingsWindow = nil
		return false
	})
	g.settingsWindow = settingsWindow

	fontFamily := g.guiSettings.FontFamily
	defaultFontOption := g.tr(fontOptionDefault)
	fontOptions := map[string]string{defaultFontOption: ""}
	fontSelect, err := gtk.ComboBoxTextNew()
	mustOK(err)
	fontSelect.Append("", defaultFontOption)
	fontSelect.SetActiveID("")
	fontSelect.SetSensitive(false)
	fontStatus, err := gtk.LabelNew(g.tr("正在读取系统已安装字体列表…"))
	mustOK(err)
	fontStatus.SetXAlign(0)
	fontStatus.SetLineWrap(true)

	themeMode := g.guiSettings.ThemeMode
	themeSelect, err := gtk.ComboBoxTextNew()
	mustOK(err)
	themeOptions := []string{g.tr("浅色"), g.tr("深色"), g.tr("跟随系统")}
	for index, option := range themeOptions {
		themeSelect.Append(fmt.Sprintf("theme%d", index), option)
	}
	themeSelect.SetActiveID(themeModeID(themeMode))
	themeSelect.Connect("changed", func(combo *gtk.ComboBoxText) {
		themeMode = themeModeFromID(combo.GetActiveID())
	})

	language := g.guiSettings.Language
	languageSelect, err := gtk.ComboBoxTextNew()
	mustOK(err)
	languageSelect.Append("zh-CN", "简体中文")
	languageSelect.Append("en-US", "English")
	languageSelect.SetActiveID(language)
	languageSelect.Connect("changed", func(combo *gtk.ComboBoxText) {
		if id := combo.GetActiveID(); id != "" {
			language = id
		}
	})

	sizeScale, err := gtk.ScaleNewWithRange(gtk.ORIENTATION_HORIZONTAL, float64(minFontSize), float64(maxFontSize), 1)
	mustOK(err)
	sizeScale.SetValue(float64(g.guiSettings.FontSize))
	sizeLabel, err := gtk.LabelNew(fmt.Sprintf("%.0f", g.guiSettings.FontSize))
	mustOK(err)
	sizeScale.Connect("value-changed", func(scale *gtk.Scale) {
		sizeLabel.SetText(fmt.Sprintf("%.0f", math.Round(scale.GetValue())))
	})

	grid, err := gtk.GridNew()
	mustOK(err)
	grid.SetRowSpacing(10)
	grid.SetColumnSpacing(12)

	fontBox, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	mustOK(err)
	fontBox.PackStart(fontSelect, false, false, 0)
	fontBox.PackStart(fontStatus, false, false, 0)
	sizeBox, err := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)
	mustOK(err)
	sizeBox.PackStart(sizeScale, true, true, 0)
	sizeBox.PackStart(sizeLabel, false, false, 0)

	formRow(grid, 0, g.tr("系统字体"), fontBox)
	formRow(grid, 1, g.tr("字号（10–32）"), sizeBox)
	formRow(grid, 2, g.tr("背景主题"), themeSelect)
	formRow(grid, 3, g.tr("界面语言"), languageSelect)

	card, err := gtk.FrameNew("")
	mustOK(err)
	card.SetBorderWidth(12)
	card.Add(grid)

	header, err := gtk.LabelNew(g.tr("选择系统已安装字体；设置会立即应用并保存供下次启动使用。"))
	mustOK(err)
	header.SetXAlign(0)
	header.SetLineWrap(true)

	cancelButton, err := gtk.ButtonNewWithLabel(g.tr("取消"))
	mustOK(err)
	cancelButton.Connect("clicked", func() { settingsWindow.Close() })
	applyButton, err := gtk.ButtonNewWithLabel(g.tr("保存并应用"))
	mustOK(err)
	applyButton.SetSensitive(false)
	applyButton.Connect("clicked", func() {
		next := guiSettings{
			FontFamily: fontFamily,
			FontSize:   float32(math.Round(sizeScale.GetValue())),
			ThemeMode:  themeMode,
			Language:   language,
		}
		if next.FontFamily != "" {
			fonts, err := installedSystemFonts()
			if err != nil {
				g.showError(fmt.Errorf("读取系统字体列表失败：%w", err), settingsWindow)
				return
			}
			if resolved, found := resolveFontFamily(fonts, next.FontFamily); found {
				next.FontFamily = resolved
			} else {
				g.showError(fmt.Errorf("系统中未找到字体 %q", next.FontFamily), settingsWindow)
				return
			}
		}
		previous := g.guiSettings
		g.guiSettings = next
		if err := g.applyAppearance(); err != nil {
			g.guiSettings = previous
			g.showError(err, settingsWindow)
			return
		}
		if err := saveGUISettings(next); err != nil {
			g.showError(fmt.Errorf("保存 %s 失败：%w", guiSettingsPath(), err), settingsWindow)
			return
		}
		g.applyLanguage()
		g.setStatus("GUI 设置已保存并应用")
		settingsWindow.Close()
	})

	buttonRow, err := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)
	mustOK(err)
	buttonRow.PackEnd(cancelButton, false, false, 0)
	buttonRow.PackEnd(applyButton, false, false, 0)

	content, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 10)
	mustOK(err)
	content.SetBorderWidth(12)
	content.PackStart(header, false, false, 0)
	content.PackStart(card, true, true, 0)
	content.PackStart(buttonRow, false, false, 0)
	settingsWindow.Add(content)
	settingsWindow.ShowAll()

	go func() {
		fonts, err := installedSystemFonts()
		uiThread(func() {
			if g.settingsWindow != settingsWindow {
				return
			}
			fontSelect.RemoveAll()
			fontOptions = map[string]string{defaultFontOption: ""}
			fontSelect.Append("", defaultFontOption)
			selectedID := ""
			foundSelected := fontFamily == ""
			for _, installed := range fonts {
				option := displayFontFamily(installed.Family)
				fontOptions[option] = installed.Family
				fontSelect.Append(installed.Family, option)
				if installed.Family == fontFamily {
					selectedID = installed.Family
					foundSelected = true
				}
			}
			fontSelect.Connect("changed", func(combo *gtk.ComboBoxText) {
				fontFamily = fontOptions[combo.GetActiveText()]
			})
			fontSelect.SetActiveID(selectedID)
			if err != nil {
				fontFamily = ""
				fontStatus.SetText(g.trf("读取字体列表失败：%s", g.localizeError(err).Error()))
			} else if !foundSelected {
				fontFamily = ""
				fontStatus.SetText(g.tr("此前保存的字体当前不可用，已改选系统默认字体。"))
			} else {
				fontStatus.SetText(g.trf("找到 %d 个可用的系统字体", len(fonts)))
			}
			fontSelect.SetSensitive(true)
			applyButton.SetSensitive(true)
		})
	}()
}

// themeModeID 把主题模式映射为下拉框的 ID。
func themeModeID(mode string) string {
	switch mode {
	case themeModeDark:
		return "theme1"
	case themeModeSystem:
		return "theme2"
	default:
		return "theme0"
	}
}

// themeModeFromID 把下拉框的 ID 映射回主题模式。
func themeModeFromID(id string) string {
	switch id {
	case "theme1":
		return themeModeDark
	case "theme2":
		return themeModeSystem
	default:
		return themeModeLight
	}
}
