package anititleparser

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

func cleanInput(s string) string {
	if strings.ContainsAny(s, "\r\n") {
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

func stripExtension(s string, rules *ruleset.Compiled) (string, string) {
	dot := strings.LastIndexByte(s, '.')
	if dot <= 0 || len(s)-dot-1 > 5 {
		return s, ""
	}
	if e, ok := rules.LookupDict(s[dot+1:]); ok && e.Kind == ruleset.KindContainer && len(e.Values) > 0 {
		return s[:dot], e.Values[0].Norm
	}
	return s, ""
}

func isReleaseDate(s string) (int, bool) {
	if len(s) != 10 {
		return 0, false
	}
	sep := s[4]
	if (sep != '.' && sep != '-') || s[7] != sep {
		return 0, false
	}
	y, okY := parseUint(s[0:4])
	m, okM := parseUint(s[5:7])
	d, okD := parseUint(s[8:10])
	if !okY || !okM || !okD || y < 1950 || y > 2099 || m < 1 || m > 12 || d < 1 || d > 31 {
		return 0, false
	}
	return y, true
}

// --- 第一步：按顶层配对括号切块 ---

var bracketPairs = map[rune]struct {
	close rune
	kind  bracketKind
}{
	'[': {']', bracketSquare},
	'【': {'】', bracketSquare},
	'(': {')', bracketParen},
	'（': {'）', bracketParen},
	'{': {'}', bracketBrace},
}

func splitBlocks(doc *document, s string) {
	plainStart := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		br, isOpen := bracketPairs[r]
		if !isOpen {
			i += size
			continue
		}
		closePos, ok := findCloseBracket(s, i+size, r, br.close)
		if !ok {
			i += size
			continue
		}
		addBlock(doc, s, plainStart, i, bracketNone)
		addBlock(doc, s, i+size, closePos, br.kind)
		_, closeSize := utf8.DecodeRuneInString(s[closePos:])
		i = closePos + closeSize
		plainStart = i
	}
	addBlock(doc, s, plainStart, len(s), bracketNone)
}

func findCloseBracket(s string, from int, open, close rune) (int, bool) {
	depth := 1
	for j := from; j < len(s); {
		r, size := utf8.DecodeRuneInString(s[j:])
		switch r {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return j, true
			}
		}
		j += size
	}
	return 0, false
}

func addBlock(doc *document, s string, start, end int, kind bracketKind) {
	for start < end && isSpaceByte(s[start]) {
		start++
	}
	for end > start && isSpaceByte(s[end-1]) {
		end--
	}
	if start >= end {
		return
	}
	role := roleUnknown
	if kind == bracketBrace {
		role = roleAlias
	}
	doc.blocks = append(doc.blocks, block{raw: s[start:end], start: start, end: end, bracket: kind, role: role})
}

// --- 第二步：块内切词元（分隔符 + exact 提取 + 基础分隔） ---

func tokenizeBlocks(doc *document, rules *ruleset.Compiled) {
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		b.tokStart = len(doc.tokens)
		tokenizeBlock(doc, bi, rules)
		b.tokEnd = len(doc.tokens)
	}
}

func tokenizeBlock(doc *document, bi int, rules *ruleset.Compiled) {
	b := &doc.blocks[bi]
	raw := b.raw
	if b.role == roleAlias || (b.enclosed() && rules.IsNoiseBlock(raw)) {
		doc.tokens = append(doc.tokens, token{
			text: raw, start: b.start, end: b.start + len(raw), blockIdx: bi,
		})
		return
	}

	separators := rules.Separators()
	tokStart := -1
	delim := delimNone

	emit := func(st, ed int) {
		for st < ed && isSpaceByte(raw[st]) {
			st++
		}
		for ed > st && isSpaceByte(raw[ed-1]) {
			ed--
		}
		if st >= ed || isConnectorOnly(raw[st:ed]) {
			return
		}
		doc.tokens = append(doc.tokens, token{
			text:      raw[st:ed],
			start:     b.start + st,
			end:       b.start + ed,
			blockIdx:  bi,
			delimPrev: delim,
		})
		delim = delimNone
	}

	flush := func(end int) {
		if tokStart >= 0 && tokStart < end {
			emit(tokStart, end)
		}
		tokStart = -1
	}

	for i := 0; i < len(raw); {
		if n := separatorAt(raw, i, separators); n > 0 {
			flush(i)
			delim = delimSep
			i += n
			continue
		}
		if n := matchExactAt(raw, i, rules); n > 0 {
			flush(i)
			emit(i, i+n)
			i += n
			continue
		}
		if raw[i] == '-' && tokStart < 0 && (i == 0 || hasSpaceBefore(raw, i)) &&
			(i+1 >= len(raw) || isSpaceByte(raw[i+1]) || isASCIIDigit(raw[i+1])) {
			delim = delimDash
			i++
			continue
		}

		r, size := utf8.DecodeRuneInString(raw[i:])
		if r == ' ' || r == '\t' || r == '　' || isTokenDelim(r) {
			flush(i)
			i += size
			continue
		}
		if tokStart < 0 {
			tokStart = i
		}
		i += size
	}
	flush(len(raw))
}

func separatorAt(raw string, i int, separators []string) int {
	for _, sep := range separators {
		if strings.HasPrefix(raw[i:], sep) {
			if sep == "/" && i > 0 && i+1 < len(raw) && isASCIIDigit(raw[i-1]) && isASCIIDigit(raw[i+1]) {
				return 0
			}
			return len(sep)
		}
	}
	return 0
}

func matchExactAt(raw string, i int, rules *ruleset.Compiled) int {
	tail := raw[i:]
	for _, re := range rules.ExactNoiseRegex() {
		if loc := re.FindStringIndex(tail); loc != nil && loc[1] > 0 && hasExactBoundary(raw, i, i+loc[1]) {
			return loc[1]
		}
	}
	for _, p := range rules.ExactPatterns() {
		if n := p.MatchPrefix(tail); n > 0 && hasExactBoundary(raw, i, i+n) {
			return n
		}
	}
	for _, w := range rules.ExactWords() {
		if n, ok := hasPrefixFold(tail, w); ok && hasExactBoundary(raw, i, i+n) {
			return n
		}
	}
	return 0
}

// hasExactBoundary 保证精确提取不会从英文单词中间或数字区间（如 01-02、1-4）中间截断
func hasExactBoundary(s string, start, end int) bool {
	if isASCIIAlnum(s[start]) && start > 0 && isASCIIAlnum(s[start-1]) {
		return false
	}
	if isASCIIAlnum(s[end-1]) && end < len(s) && isASCIIAlnum(s[end]) {
		return false
	}
	if isASCIIDigit(s[start]) && start >= 2 && isNumBridge(s[start-1]) && isASCIIDigit(s[start-2]) {
		return false
	}
	if isASCIIDigit(s[end-1]) && end+1 < len(s) && isNumBridge(s[end]) && isASCIIDigit(s[end+1]) {
		return false
	}
	return true
}

func isNumBridge(b byte) bool { return b == '-' || b == '~' }

// hasPrefixFold 判断 s 是否以小写词 lowerPrefix 开头（大小写无关），返回在 s 中匹配的字节长度
func hasPrefixFold(s, lowerPrefix string) (int, bool) {
	if len(s) < len(lowerPrefix) {
		return 0, false
	}
	si, pi := 0, 0
	for pi < len(lowerPrefix) {
		if si >= len(s) {
			return 0, false
		}
		pb := lowerPrefix[pi]
		sb := s[si]
		if pb < utf8.RuneSelf && sb < utf8.RuneSelf {
			if sb >= 'A' && sb <= 'Z' {
				sb += 'a' - 'A'
			}
			if sb != pb {
				return 0, false
			}
			si++
			pi++
			continue
		}
		sr, sSz := utf8.DecodeRuneInString(s[si:])
		pr, pSz := utf8.DecodeRuneInString(lowerPrefix[pi:])
		if sr != pr && unicode.ToLower(sr) != pr {
			return 0, false
		}
		si += sSz
		pi += pSz
	}
	return si, true
}

func isTokenDelim(r rune) bool {
	switch r {
	case '_', '+', '&', '＆', ',', ';', '；':
		return true
	default:
		return false
	}
}

func isConnectorOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '-' && s[i] != '.' {
			return false
		}
	}
	return true
}

func isSpaceByte(b byte) bool { return b == ' ' || b == '\t' }

func hasSpaceBefore(s string, i int) bool {
	if i <= 0 {
		return false
	}
	if isSpaceByte(s[i-1]) {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return r == '　'
}
