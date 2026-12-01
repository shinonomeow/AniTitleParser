package anititleparser

import "unicode/utf8"

// scriptKind 表示片段的主要文字脚本类型
type scriptKind uint8

const (
	scriptNeutral scriptKind = iota
	scriptCJK                // 汉字为主（无假名）
	scriptJP                 // 包含日文假名
	scriptLatin              // 拉丁字母为主
	scriptMixed              // 同一词内混排（如 假面骑士Geats、2.5次元）
)

// isHan 判断是否为 CJK 统一表意文字（汉字）
func isHan(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF)
}

// isKana 判断是否为日文平假名或片假名（含长音符 ー）
func isKana(r rune) bool {
	return (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF)
}

// isASCIILetter 判断是否为 ASCII 英文字母
func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// isASCIIDigit 判断是否为 ASCII 数字
func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// isASCIIHex 判断是否为十六进制字符
func isASCIIHex(b byte) bool {
	return isASCIIDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// equalFoldASCII 判断 s 与全小写目标 lower 是否 ASCII 忽略大小写相等（零分配）
func equalFoldASCII(s, lower string) bool {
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

// hasPrefixFoldASCII 判断 s 是否以全小写 prefix 开头（ASCII 忽略大小写，零分配）
func hasPrefixFoldASCII(s, lowerPrefix string) bool {
	if len(s) < len(lowerPrefix) {
		return false
	}
	return equalFoldASCII(s[:len(lowerPrefix)], lowerPrefix)
}

// hasSuffixFoldASCII 判断 s 是否以全小写 suffix 结尾（ASCII 忽略大小写，零分配）
func hasSuffixFoldASCII(s, lowerSuffix string) bool {
	if len(s) < len(lowerSuffix) {
		return false
	}
	return equalFoldASCII(s[len(s)-len(lowerSuffix):], lowerSuffix)
}

// parseUint 解析纯 ASCII 无符号整数，失败返回 (0, false)
func parseUint(s string) (int, bool) {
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

// parseChineseDigit 将单个中文数字（一~十）或阿拉伯数字转为整数
func parseChineseOrArabic(s string) (int, bool) {
	if n, ok := parseUint(s); ok {
		return n, true
	}
	if v, ok := chineseNumbers[s]; ok {
		return v, true
	}
	return 0, false
}

// classifyWordScript 判断单个词（无空格）的脚本类型
func classifyWordScript(s string) scriptKind {
	var han, kana, latin int
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if isASCIILetter(b) {
				latin++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case isKana(r):
			kana++
		case isHan(r):
			han++
		}
		i += size
	}
	if kana > 0 && latin == 0 {
		return scriptJP
	}
	if han > 0 && latin == 0 {
		return scriptCJK
	}
	if latin > 0 && han == 0 && kana == 0 {
		return scriptLatin
	}
	if (han > 0 || kana > 0) && latin > 0 {
		return scriptMixed
	}
	return scriptNeutral
}

// classifySegmentLanguage 判断一个标题候选片段的语言归属（ZH / JP / EN）
func classifySegmentLanguage(s string) scriptKind {
	var han, kana, latin int
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if isASCIILetter(b) {
				latin++
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case isKana(r):
			kana++
		case isHan(r):
			han++
		}
		i += size
	}
	// 含有假名优先归类为日文（日文标题常混汉字+假名，如 朱色の仮面、彼女の友达、ゆるキャン△）
	if kana >= 1 {
		return scriptJP
	}
	if han >= 2 || (han >= 1 && latin == 0) {
		return scriptCJK
	}
	if latin >= 2 {
		return scriptLatin
	}
	if han == 1 {
		return scriptCJK
	}
	if kana == 1 {
		return scriptJP
	}
	if latin == 1 {
		return scriptLatin
	}
	return scriptNeutral
}

// trimTitlePunct 去除标题片段首尾多余的空白及孤立连接符
func trimTitlePunct(s string) string {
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
		if stringsHasPrefixFullWidthDelim(s) {
			_, sz := utf8.DecodeRuneInString(s)
			s = s[sz:]
			continue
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
		r, sz := utf8.DecodeLastRuneInString(s)
		if r == '／' || r == '★' || r == '　' {
			s = s[:len(s)-sz]
			continue
		}
		break
	}
	return s
}

func stringsHasPrefixFullWidthDelim(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '／' || r == '★' || r == '　'
}

func appendUnique(dst []string, val string) []string {
	if val == "" {
		return dst
	}
	for _, x := range dst {
		if x == val {
			return dst
		}
	}
	return append(dst, val)
}
