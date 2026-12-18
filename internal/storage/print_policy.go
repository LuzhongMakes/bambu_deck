package storage

import (
	"strings"
	"unicode"
)

// PrintBlockReason applies to starting a job, not to observing or controlling an existing one.
func PrintBlockReason(model string) string {
	key := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' || r == '_' {
			return -1
		}
		return unicode.ToUpper(r)
	}, model)
	for _, prefix := range []string{"BAMBULAB", "BAMBU", "BBL", "拓竹"} {
		if strings.HasPrefix(key, prefix) {
			key = strings.TrimPrefix(key, prefix)
			break
		}
	}
	if key == "A1" || strings.HasPrefix(key, "A1MINI") || (strings.HasPrefix(key, "A2") && (len(key) == 2 || key[2] < '0' || key[2] > '9')) {
		return "本系统暂不支持该机型通过局域网或云端发起打印，请使用 Bambu Studio 或 Bambu Handy。"
	}
	return ""
}
