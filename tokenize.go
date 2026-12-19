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

// --- Pass 0: 按顶层配对括号初始化扁平 Block 列表 ---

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
	doc.blocks = append(doc.blocks, Block{
		Start:   start,
		End:     end,
		Text:    s[start:end],
		Bracket: kind,
		SplitBy: "bracket",
	})
}

// --- Pass 2: 通用再划分（分隔符 -> exact 裂变 -> 空白/连接符/独立连字符） ---

func refineBlocks(doc *document, rules *ruleset.Compiled) {
	splitBlocksBySeparators(doc, rules)
	splitByExact(doc, rules)
	splitBySpaceAndDelims(doc)
}

func splitBlocksBySeparators(doc *document, rules *ruleset.Compiled) {
	seps := rules.Separators()
	if len(seps) == 0 {
		return
	}
	for bi := 0; bi < len(doc.blocks); {
		b := doc.blocks[bi]
		if b.Kind != ruleset.KindUnknown || b.Bracket == bracketBrace {
			bi++
			continue
		}
		raw := b.Text
		var parts []subSpan
		segStart := 0
		pendingDelim := delimNone
		changed := false

		for i := 0; i < len(raw); {
			if n := separatorAt(raw, i, seps); n > 0 {
				if st, ed, ok := trimSpan(raw, segStart, i); ok {
					parts = append(parts, subSpan{start: b.Start + st, end: b.Start + ed, delimPrev: pendingDelim})
				}
				pendingDelim = delimSep
				i += n
				segStart = i
				changed = true
				continue
			}
			_, sz := utf8.DecodeRuneInString(raw[i:])
			i += sz
		}
		if !changed {
			bi++
			continue
		}
		if st, ed, ok := trimSpan(raw, segStart, len(raw)); ok {
			parts = append(parts, subSpan{start: b.Start + st, end: b.Start + ed, delimPrev: pendingDelim})
		}
		bi = doc.splitAt(bi, parts, "sep")
	}
}

func splitByExact(doc *document, rules *ruleset.Compiled) {
	for bi := 0; bi < len(doc.blocks); {
		b := doc.blocks[bi]
		if b.Kind != ruleset.KindUnknown || b.Bracket == bracketBrace {
			bi++
			continue
		}
		raw := b.Text
		var parts []subSpan
		segStart := 0
		hasExact := false

		for i := 0; i < len(raw); {
			if n := matchExactAt(raw, i, rules); n > 0 {
				if st, ed, ok := trimSpan(raw, segStart, i); ok {
					parts = append(parts, subSpan{start: b.Start + st, end: b.Start + ed})
				}
				parts = append(parts, subSpan{
					start:   b.Start + i,
					end:     b.Start + i + n,
					splitBy: "exact",
				})
				i += n
				segStart = i
				hasExact = true
				continue
			}
			_, sz := utf8.DecodeRuneInString(raw[i:])
			i += sz
		}
		if !hasExact {
			bi++
			continue
		}
		if st, ed, ok := trimSpan(raw, segStart, len(raw)); ok {
			parts = append(parts, subSpan{start: b.Start + st, end: b.Start + ed})
		}
		bi = doc.splitAt(bi, parts, "exact_rem")
	}
}

func splitBySpaceAndDelims(doc *document) {
	for bi := 0; bi < len(doc.blocks); {
		b := doc.blocks[bi]
		if b.Kind != ruleset.KindUnknown || b.Bracket == bracketBrace || b.SplitBy == "exact" {
			bi++
			continue
		}
		raw := b.Text
		var parts []subSpan
		tokStart := -1
		delim := delimNone

		emit := func(st, ed int) {
			if st, ed, ok := trimSpan(raw, st, ed); ok {
				parts = append(parts, subSpan{start: b.Start + st, end: b.Start + ed, delimPrev: delim})
				delim = delimNone
			}
		}
		flush := func(end int) {
			if tokStart >= 0 && tokStart < end {
				emit(tokStart, end)
			}
			tokStart = -1
		}

		for i := 0; i < len(raw); {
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

		// 若块尾留下独立连字符（如 "标题 - " 后接 exact 块），把 delimDash 传递给下一个同单元块
		trailingDelim := delim
		nextIdx := doc.splitAt(bi, parts, "space")
		if trailingDelim != delimNone && nextIdx < len(doc.blocks) && nextIdx > 0 &&
			doc.sameUnitAdjacent(nextIdx-1, nextIdx, doc.blocks[nextIdx].Bracket) &&
			doc.blocks[nextIdx].DelimPrev == delimNone {
			doc.blocks[nextIdx].DelimPrev = trailingDelim
		}
		bi = nextIdx
	}
}

func trimSpan(raw string, st, ed int) (int, int, bool) {
	for st < ed && isSpaceByte(raw[st]) {
		st++
	}
	for ed > st && isSpaceByte(raw[ed-1]) {
		ed--
	}
	if st >= ed || isConnectorOnly(raw[st:ed]) {
		return 0, 0, false
	}
	return st, ed, true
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
