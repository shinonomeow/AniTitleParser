package lexer

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// CleanInput 去除换行符与首尾空白
func CleanInput(s string) string {
	if strings.IndexAny(s, "\r\n") >= 0 {
		var b strings.Builder
		b.Grow(len(s))
		for i := 0; i < len(s); i++ {
			if s[i] != '\r' && s[i] != '\n' {
				b.WriteByte(s[i])
			}
		}
		s = b.String()
	}
	return strings.TrimSpace(s)
}

// StripExtension 剥离末尾视频容器扩展名（如 .mp4 / .mkv）
func StripExtension(s string, rules *ruleset.Compiled) (string, string) {
	dot := strings.LastIndexByte(s, '.')
	if dot <= 0 || len(s)-dot-1 > 5 {
		return s, ""
	}
	if e, ok := rules.LookupDict(s[dot+1:]); ok && e.Kind == ruleset.KindContainer && len(e.Values) > 0 {
		return s[:dot], e.Values[0].Norm
	}
	return s, ""
}

// IsReleaseDateFormat 判断字符串是否为 YYYY.MM.DD 或 YYYY-MM-DD 发布日期
func IsReleaseDateFormat(s string) (int, bool) {
	if len(s) != 10 {
		return 0, false
	}
	sep := s[4]
	if (sep != '.' && sep != '-') || s[7] != sep {
		return 0, false
	}
	y, okY := ParseUint(s[0:4])
	m, okM := ParseUint(s[5:7])
	d, okD := ParseUint(s[8:10])
	if !okY || !okM || !okD || y < 1950 || y > 2099 || m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, false
	}
	return y, true
}
