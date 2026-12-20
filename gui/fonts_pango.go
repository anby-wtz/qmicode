package gui

/*
#cgo pkg-config: pango pangocairo
#include <pango/pangocairo.h>
#include <stdlib.h>
#include <string.h>

static int qmiListFontFamilies(char ***names) {
	PangoFontMap *fontmap = pango_cairo_font_map_get_default();
	PangoFontFamily **families;
	int count;
	pango_font_map_list_families(fontmap, &families, &count);
	*names = (char **)malloc(sizeof(char *) * (size_t)(count > 0 ? count : 1));
	for (int i = 0; i < count; i++) {
		const char *name = pango_font_family_get_name(families[i]);
		(*names)[i] = strdup(name != NULL ? name : "");
	}
	g_free(families);
	return count;
}

static void qmiFreeFontFamilies(char **names, int count) {
	for (int i = 0; i < count; i++) {
		free(names[i]);
	}
	free(names);
}
*/
import "C"

import (
	"sort"
	"unsafe"
)

// systemFontFamilies 通过 Pango 的 Cairo 字体映射列出系统已安装的字体族名。
func systemFontFamilies() ([]string, error) {
	var names **C.char
	count := C.qmiListFontFamilies(&names)
	if names != nil {
		defer C.qmiFreeFontFamilies(names, count)
	}
	result := make([]string, 0, int(count))
	if names == nil || count <= 0 {
		return result, nil
	}
	raw := unsafe.Slice((**C.char)(unsafe.Pointer(names)), int(count))
	for _, name := range raw {
		if name == nil {
			continue
		}
		family := C.GoString(name)
		if family != "" {
			result = append(result, family)
		}
	}
	sort.Strings(result)
	return result, nil
}
