package lexer

import "unicode/utf8"

// ScriptKind 表示文本片段的主要文字脚本类型
type ScriptKind uint8

const (
	ScriptNeutral ScriptKind = iota
	ScriptCJK                // 汉字为主（无假名）
	ScriptJP                 // 包含日文假名
	ScriptLatin              // 拉丁字母为主
	ScriptMixed              // 同一词内混排（如 假面骑士Geats、2.5次元）
)

// ScriptInfo 是词元在分词阶段预计算的字符脚本统计，供后续所有阶段复用
type ScriptInfo struct {
	Han      uint16
	Kana     uint16
	Latin    uint16
	Digits   uint16
	AllUpper bool
	Kind     ScriptKind
}

// CJKCount 返回汉字与假名总数
func (s ScriptInfo) CJKCount() int {
	return int(s.Han) + int(s.Kana)
}

// IsHan 判断是否为 CJK 统一表意文字（汉字）
func IsHan(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF)
}

// IsKana 判断是否为日文平假名或片假名（含长音符 ー）
func IsKana(r rune) bool {
	return (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF)
}

// IsASCIILetter 判断是否为 ASCII 英文字母
func IsASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// IsASCIIDigit 判断是否为 ASCII 数字
func IsASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// IsASCIIHex 判断是否为十六进制字符
func IsASCIIHex(b byte) bool {
	return IsASCIIDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// EqualFoldASCII 判断 s 与全小写目标 lower 是否 ASCII 忽略大小写相等（零分配）
func EqualFoldASCII(s, lower string) bool {
	if len(s) != len(lower) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

// HasPrefixFoldASCII 判断 s 是否以全小写 prefix 开头（ASCII 忽略大小写，零分配）
func HasPrefixFoldASCII(s, lowerPrefix string) bool {
	if len(s) < len(lowerPrefix) {
		return false
	}
	return EqualFoldASCII(s[:len(lowerPrefix)], lowerPrefix)
}

// HasSuffixFoldASCII 判断 s 是否以全小写 suffix 结尾（ASCII 忽略大小写，零分配）
func HasSuffixFoldASCII(s, lowerSuffix string) bool {
	if len(s) < len(lowerSuffix) {
		return false
	}
	return EqualFoldASCII(s[len(s)-len(lowerSuffix):], lowerSuffix)
}

// ParseUint 解析纯 ASCII 无符号整数，失败返回 (0, false)
func ParseUint(s string) (int, bool) {
	if len(s) == 0 || len(s) > 9 {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// AnalyzeScript 统计词元的脚本信息
func AnalyzeScript(s string) ScriptInfo {
	info := ScriptInfo{AllUpper: true}
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if IsASCIILetter(b) {
				info.Latin++
				if b >= 'a' && b <= 'z' {
					info.AllUpper = false
				}
			} else if IsASCIIDigit(b) {
				info.Digits++
			}
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		switch {
		case IsKana(r):
			info.Kana++
		case IsHan(r):
			info.Han++
		}
		i += sz
	}
	switch {
	case info.Kana > 0 && info.Latin == 0:
		info.Kind = ScriptJP
	case info.Han > 0 && info.Latin == 0:
		info.Kind = ScriptCJK
	case info.Latin > 0 && info.Han == 0 && info.Kana == 0:
		info.Kind = ScriptLatin
	case (info.Han > 0 || info.Kana > 0) && info.Latin > 0:
		info.Kind = ScriptMixed
	default:
		info.Kind = ScriptNeutral
	}
	return info
}

// ClassifySegmentLanguage 判断一个标题候选片段的语言归属（ZH / JP / EN）
func ClassifySegmentLanguage(s string) ScriptKind {
	info := AnalyzeScript(s)
	if info.Kana >= 1 {
		return ScriptJP
	}
	if info.Han >= 2 || (info.Han >= 1 && info.Latin == 0) {
		return ScriptCJK
	}
	if info.Latin >= 2 {
		return ScriptLatin
	}
	if info.Han == 1 {
		return ScriptCJK
	}
	if info.Latin == 1 {
		return ScriptLatin
	}
	return ScriptNeutral
}

// TrimTitlePunct 去除标题片段首尾多余空白、分隔符及孤立连接符
func TrimTitlePunct(s string) string {
	for len(s) > 0 {
		b := s[0]
		if b == ' ' || b == '\t' || b == '/' || b == '|' || b == '\\' || b == '~' || b == '_' || b == '+' {
			s = s[1:]
			continue
		}
		// 仅去除后面紧跟空格的孤立前导 '-'，保留如 "-Fluorite"
		if b == '-' && (len(s) == 1 || s[1] == ' ' || s[1] == '\t') {
			s = s[1:]
			continue
		}
		if b >= utf8.RuneSelf {
			r, sz := utf8.DecodeRuneInString(s)
			if isTrimDelimRune(r) {
				s = s[sz:]
				continue
			}
		}
		break
	}
	for len(s) > 0 {
		b := s[len(s)-1]
		if b == ' ' || b == '\t' || b == '/' || b == '|' || b == '\\' || b == '~' || b == '_' || b == '+' {
			s = s[:len(s)-1]
			continue
		}
		// 仅去除前面紧跟空格的孤立尾随 '-'，保留如 "Song-"
		if b == '-' && (len(s) == 1 || s[len(s)-2] == ' ' || s[len(s)-2] == '\t') {
			s = s[:len(s)-1]
			continue
		}
		if b >= utf8.RuneSelf {
			r, sz := utf8.DecodeLastRuneInString(s)
			if isTrimDelimRune(r) {
				s = s[:len(s)-sz]
				continue
			}
		}
		break
	}
	return s
}

func isTrimDelimRune(r rune) bool {
	switch r {
	case '／', '｜', '❘', '⯎', '★', '　':
		return true
	default:
		return false
	}
}
