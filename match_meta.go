package anititleparser

import (
	"strings"
	"unicode/utf8"
)

type subPiece struct {
	text      string
	kind      TokenKind
	norm      string
	asciiFold bool
}

// tryParseSubCompound 按 Rules 编译出的词表扫描中文连写字幕/媒体标签（要求 100% 命中，零误伤番名）
func tryParseSubCompound(tok *Token, enclosed bool, pieces []subPiece, meta *Metadata) bool {
	s := tok.Text
	hasNonASCII := false
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			hasNonASCII = true
			break
		}
	}
	if !hasNonASCII || (!enclosed && utf8.RuneCountInString(s) == 1) {
		return false
	}

	var langs [4]string
	var types [4]string
	langCount, typeCount := 0, 0
	var container string

	for pos := 0; pos < len(s); {
		matched := false
		rem := s[pos:]
		for _, piece := range pieces {
			if len(rem) < len(piece.text) {
				continue
			}
			ok := strings.HasPrefix(rem, piece.text)
			if piece.asciiFold {
				ok = hasPrefixFoldASCII(rem, piece.text)
			}
			if !ok {
				continue
			}
			switch piece.kind {
			case kindSubLang:
				if langCount < len(langs) {
					langs[langCount] = piece.norm
					langCount++
				}
			case kindSubType:
				if typeCount < len(types) {
					types[typeCount] = piece.norm
					typeCount++
				}
			case kindContainer:
				container = piece.norm
			}
			pos += len(piece.text)
			matched = true
			break
		}
		if !matched {
			return false
		}
	}

	if langCount == 0 && typeCount == 0 {
		return false
	}
	if langCount > 0 {
		tok.Kind = kindSubLang
	} else {
		tok.Kind = kindSubType
	}
	for i := 0; i < langCount; i++ {
		addSubLang(meta, langs[i])
	}
	for i := 0; i < typeCount; i++ {
		addSubType(meta, types[i])
	}
	if container != "" && meta.Container == "" {
		meta.Container = container
	}
	return true
}

func isMonthBroadcastTag(s string) bool {
	if len(s) >= 7 && isASCIIDigit(s[0]) && isASCIIDigit(s[1]) && isASCIIDigit(s[2]) && isASCIIDigit(s[3]) &&
		strings.HasPrefix(s[4:], "年") && strings.Contains(s[4+len("年"):], "月") {
		return true
	}
	idx := strings.Index(s, "月")
	if idx <= 0 {
		return strings.HasSuffix(s, "季新番") && utf8.RuneCountInString(s) <= 5
	}
	prefix := s[:idx]
	suffix := s[idx+len("月"):]
	validPre := false
	if n, ok := parseUint(prefix); ok && n >= 1 && n <= 12 {
		validPre = true
	} else if prefix == "一" || prefix == "四" || prefix == "七" || prefix == "十" ||
		prefix == "春" || prefix == "夏" || prefix == "秋" || prefix == "冬" {
		validPre = true
	}
	if !validPre {
		return false
	}
	return suffix == "" || strings.HasPrefix(suffix, "新番") || strings.HasPrefix(suffix, "短剧") || strings.HasPrefix(suffix, "番剧")
}

var sizeUnits = [...]string{"mib", "gib", "kib", "mb", "gb", "kb"}

func isFileSizeBlock(tokens []Token) bool {
	if len(tokens) == 2 && isNumberOrDecimal(tokens[0].Text) && isSizeUnit(tokens[1].Text) {
		return true
	}
	if len(tokens) == 1 {
		s := tokens[0].Text
		for _, unit := range sizeUnits {
			if len(s) > len(unit) && hasSuffixFoldASCII(s, unit) && isNumberOrDecimal(s[:len(s)-len(unit)]) {
				return true
			}
		}
	}
	return false
}

func isSizeUnit(s string) bool {
	for _, unit := range sizeUnits {
		if equalFoldASCII(s, unit) {
			return true
		}
	}
	return false
}

func isNumberOrDecimal(s string) bool {
	if len(s) == 0 {
		return false
	}
	dots, digits := 0, 0
	for i := 0; i < len(s); i++ {
		if isASCIIDigit(s[i]) {
			digits++
		} else if s[i] == '.' && dots == 0 && i > 0 && i < len(s)-1 {
			dots++
		} else {
			return false
		}
	}
	return digits > 0
}

func isCRC32(s string) bool {
	if len(s) != 8 {
		return false
	}
	hasDigit, hasLetter := false, false
	for i := 0; i < 8; i++ {
		if !isASCIIHex(s[i]) {
			return false
		}
		if isASCIIDigit(s[i]) {
			hasDigit = true
		} else {
			hasLetter = true
		}
	}
	return hasDigit && hasLetter
}

func parseYear(s string) (int, bool) {
	if len(s) != 4 {
		return 0, false
	}
	y, ok := parseUint(s)
	return y, ok && y >= 1950 && y <= 2099
}

func parseReleaseDate(s string) (int, bool) {
	if len(s) != 10 {
		return 0, false
	}
	sep := s[4]
	if (sep != '.' && sep != '-') || s[7] != sep {
		return 0, false
	}
	y, okY := parseYear(s[0:4])
	m, okM := parseUint(s[5:7])
	d, okD := parseUint(s[8:10])
	if !okY || !okM || !okD || m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, false
	}
	return y, true
}

func isAudioChannel(s string) bool {
	return s == "2.0" || s == "5.1" || s == "7.1" || s == "1.0"
}

func isFrameRate(s string) bool {
	return len(s) > 3 && hasSuffixFoldASCII(s, "fps") && isNumberOrDecimal(s[:len(s)-3])
}

func isSceneGroupSuffix(s string) bool {
	if len(s) < 2 || len(s) > 20 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isASCIILetter(s[i]) && !isASCIIDigit(s[i]) {
			return false
		}
	}
	return true
}

func bareResolutionHeight(s string) (string, bool) {
	switch s {
	case "480":
		return "480p", true
	case "720":
		return "720p", true
	case "1080":
		return "1080p", true
	case "2160":
		return "2160p", true
	default:
		return "", false
	}
}

func parseWxHResolution(s string) (string, bool) {
	sepIdx, sepLen := -1, 1
	for i := 0; i < len(s); i++ {
		if s[i] == 'x' || s[i] == 'X' {
			sepIdx = i
			break
		}
		if s[i] >= utf8.RuneSelf {
			r, sz := utf8.DecodeRuneInString(s[i:])
			if r == '×' {
				sepIdx, sepLen = i, sz
				break
			}
			return "", false
		}
	}
	if sepIdx < 3 || sepIdx > 4 {
		return "", false
	}
	wStr, hStr := s[:sepIdx], s[sepIdx+sepLen:]
	if len(hStr) < 3 || len(hStr) > 4 {
		return "", false
	}
	w, okW := parseUint(wStr)
	h, okH := parseUint(hStr)
	if !okW || !okH || w < 320 || h < 240 {
		return "", false
	}
	switch {
	case h == 2160 || w == 3840:
		return "2160p", true
	case h == 1080 || w == 1920:
		return "1080p", true
	case h == 720 || w == 1280:
		return "720p", true
	case h == 480:
		return "480p", true
	default:
		return wStr + "x" + hStr, true
	}
}
