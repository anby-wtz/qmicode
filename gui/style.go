package gui

import (
	"fmt"
	"strings"

	"github.com/gotk3/gotk3/gtk"
)

// palette 汇集从 DeepSeek Harness 设计令牌中取用的颜色。
// 取值对应官方 design-platform.css 的浅色与深色两组语义别名。
type palette struct {
	BG                  string
	Sidebar             string
	SidebarBorder       string
	NavHover            string
	NavActive           string
	TextPrimary         string
	TextSecondary       string
	TextTertiary        string
	TextCaption         string
	Border              string
	BorderStrong        string
	Bubble              string
	Card                string
	InputBG             string
	Accent              string
	PrimaryBG           string
	PrimaryText         string
	PrimaryHover        string
	PrimaryDisabled     string
	PrimaryDisabledText string
	Error               string
	Success             string
	Shadow              string
	ShadowSoft          string
	Placeholder         string
}

func lightPalette() palette {
	return palette{
		BG:                  "#ffffff",
		Sidebar:             "#f9fafb",
		SidebarBorder:       "rgba(0,0,0,0.06)",
		NavHover:            "rgba(38,49,72,0.06)",
		NavActive:           "#ebeef2",
		TextPrimary:         "#0f1115",
		TextSecondary:       "#61666b",
		TextTertiary:        "#81858c",
		TextCaption:         "#adb2b8",
		Border:              "rgba(0,0,0,0.06)",
		BorderStrong:        "rgba(0,0,0,0.12)",
		Bubble:              "#edf3fe",
		Card:                "#fafafa",
		InputBG:             "#ffffff",
		Accent:              "#4176e6",
		PrimaryBG:           "#0f1115",
		PrimaryText:         "#ffffff",
		PrimaryHover:        "#3c3c3d",
		PrimaryDisabled:     "#adb2b8",
		PrimaryDisabledText: "#ffffff",
		Error:               "#ec1313",
		Success:             "#22c55e",
		Shadow:              "rgba(0,0,0,0.10)",
		ShadowSoft:          "rgba(0,0,0,0.05)",
		Placeholder:         "#81858c",
	}
}

func darkPalette() palette {
	return palette{
		BG:                  "#151517",
		Sidebar:             "#1b1b1c",
		SidebarBorder:       "rgba(255,255,255,0.06)",
		NavHover:            "rgba(255,255,255,0.08)",
		NavActive:           "#43454a",
		TextPrimary:         "#f9fafb",
		TextSecondary:       "#cfd3d6",
		TextTertiary:        "#adb2b8",
		TextCaption:         "#81858c",
		Border:              "rgba(255,255,255,0.08)",
		BorderStrong:        "rgba(255,255,255,0.12)",
		Bubble:              "#2c2c2e",
		Card:                "#212123",
		InputBG:             "#2c2c2e",
		Accent:              "#7aaaFF",
		PrimaryBG:           "#f9fafb",
		PrimaryText:         "#0f1115",
		PrimaryHover:        "#ebeef2",
		PrimaryDisabled:     "#43454a",
		PrimaryDisabledText: "#81858c",
		Error:               "#f25a5a",
		Success:             "#22c55e",
		Shadow:              "rgba(0,0,0,0.45)",
		ShadowSoft:          "rgba(0,0,0,0.25)",
		Placeholder:         "#81858c",
	}
}

// paletteCSS 生成一套适用于 GTK3 的样式表。
// 类名沿用 DSH 的层级：侧栏、导航项、气泡、卡片、输入浮层。
func paletteCSS(p palette) string {
	var b strings.Builder
	fmt.Fprintf(&b, `
window, dialog { background-color: %[1]s; color: %[13]s; }
label { color: %[13]s; }
button { background-image: none; background-color: %[16]s; color: %[13]s; border: 1px solid %[12]s; border-radius: 10px; padding: 5px 14px; box-shadow: none; text-shadow: none; -gtk-icon-shadow: none; }
button label { color: %[13]s; }
button:hover { background-color: %[5]s; }
button:disabled { color: %[17]s; }
button:disabled label { color: %[17]s; }
entry { background-color: %[18]s; color: %[13]s; border: 1px solid %[12]s; border-radius: 10px; padding: 6px 10px; box-shadow: none; }
entry:focus { border-color: %[21]s; }
textview text { background-color: %[1]s; color: %[13]s; }
textview selection { background-color: %[21]s; color: #ffffff; }
combobox button { background-color: %[18]s; border: 1px solid %[12]s; border-radius: 10px; padding: 4px 10px; }
combobox window { background-color: %[16]s; color: %[13]s; border-radius: 10px; }
combobox window menuitem { color: %[13]s; padding: 6px 10px; }
combobox window menuitem:hover { background-color: %[5]s; }
menu, menuitem { background-color: %[16]s; color: %[13]s; }
scale trough { background-color: %[12]s; border-radius: 4px; min-height: 4px; }
scale highlight { background-color: %[21]s; border-radius: 4px; min-height: 4px; }
scale slider { background-color: %[1]s; border: 1px solid %[12]s; }
checkbutton { color: %[13]s; }
checkbutton label { color: %[15]s; }
separator { background-color: %[11]s; min-height: 1px; }
scrollbar { background-color: transparent; border: none; }
scrollbar slider { background-color: %[12]s; border-radius: 6px; min-width: 6px; min-height: 6px; border: none; }
scrollbar slider:hover { background-color: %[17]s; }
scrolledwindow { background-color: transparent; }
scrolledwindow viewport { background-color: transparent; }
tooltip, tooltip.background { background-color: %[16]s; color: %[13]s; }

.dsh-sidebar { background-color: %[2]s; border-right: 1px solid %[3]s; }
.dsh-brand { font-weight: 700; font-size: 15pt; color: %[13]s; }
.dsh-caption { color: %[17]s; }
.dsh-secondary { color: %[15]s; }
.dsh-nav { background-color: transparent; border: none; border-radius: 10px; padding: 8px 12px; box-shadow: none; }
.dsh-nav:hover { background-color: %[5]s; }
.dsh-nav:active { background-color: %[6]s; }
.dsh-nav label { color: %[13]s; }
.dsh-nav .dsh-nav-value { color: %[17]s; }
.dsh-nav:disabled label { color: %[17]s; }
.dsh-new { border: 1px solid %[12]s; }

.dsh-ghost { background-color: transparent; border: none; padding: 5px 12px; }
.dsh-ghost:hover { background-color: %[5]s; }
.dsh-ghost:disabled label { color: %[17]s; }

.dsh-primary { background-color: %[22]s; color: %[23]s; border: none; font-weight: 600; padding: 5px 16px; }
.dsh-primary label { color: %[23]s; }
.dsh-primary:hover { background-color: %[24]s; }
.dsh-primary:disabled { background-color: %[25]s; }
.dsh-primary:disabled label { color: %[26]s; }

.dsh-send { background-color: %[22]s; border-radius: 18px; padding: 5px 18px; font-weight: 600; }
.dsh-send label { color: %[23]s; }
.dsh-send:hover { background-color: %[24]s; }
.dsh-send:disabled { background-color: %[25]s; }
.dsh-send:disabled label { color: %[26]s; }

.dsh-composer { background-color: %[18]s; border: 1px solid %[12]s; border-radius: 20px; padding: 12px; box-shadow: 0 4px 18px %[28]s; }
.dsh-input-scroll { border: none; }
textview.dsh-input { background-color: transparent; color: %[13]s; }
textview.dsh-input text { background-color: transparent; color: %[13]s; }
.dsh-placeholder { color: %[19]s; }
.dsh-check { padding: 0; }
.dsh-check label { color: %[15]s; }

.dsh-bubble { background-color: %[7]s; border-radius: 16px; padding: 10px 14px; }
.dsh-bubble label { color: %[13]s; }
.dsh-answer { color: %[13]s; }
.dsh-assistant label { color: %[13]s; }
.dsh-thought { color: %[15]s; }
.dsh-thought label { color: %[15]s; }
.dsh-card { background-color: %[16]s; border: 1px solid %[11]s; border-radius: 14px; padding: 12px; }
.dsh-card label { color: %[13]s; }
.dsh-card .dsh-card-title { color: %[15]s; font-weight: 600; }
.dsh-tool { background-color: %[16]s; border: 1px solid %[11]s; border-radius: 12px; padding: 4px 8px; }
.dsh-tool label { color: %[13]s; }
.dsh-confirm { border-color: %[21]s; }
.dsh-copy { padding: 1px 10px; }
.dsh-copy label { color: %[15]s; }
.dsh-error { color: %[27]s; }
.dsh-error label { color: %[27]s; }
`,
		p.BG, p.Sidebar, p.SidebarBorder, p.Border, p.NavHover, p.NavActive,
		p.Bubble, p.TextTertiary, p.TextSecondary, p.BorderStrong, p.Border,
		p.BorderStrong, p.TextPrimary, p.Accent, p.TextSecondary, p.Card,
		p.TextCaption, p.InputBG, p.Placeholder, p.TextPrimary, p.Accent,
		p.PrimaryBG, p.PrimaryText, p.PrimaryHover, p.PrimaryDisabled, p.PrimaryDisabledText,
		p.Error, p.ShadowSoft, p.Shadow)
	return b.String()
}

// styleClass 给控件追加一个 CSS 类。控件须实现 GetStyleContext。
func styleClass(widget interface {
	GetStyleContext() (*gtk.StyleContext, error)
}, class string) {
	context, err := widget.GetStyleContext()
	if err != nil || context == nil {
		return
	}
	context.AddClass(class)
}
