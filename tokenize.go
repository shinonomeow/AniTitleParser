package anititleparser

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

func cleanInput(s string) string {
	if strings.ContainsAny(s, "\r\n\u200b\ufeff") {
		s = strings.Map(func(r rune) rune {
			switch r {
			case '\r', '\n', '\u200b', '\ufeff':
				return -1
			default:
				return r
			}
		}, s)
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

// --- Pass 0: 按配对括号（含内层括号）切分扁平 Block 列表 ---

func matchBracket(r rune) (closeR rune, kind bracketKind) {
	switch r {
	case '[':
		return ']', bracketSquare
	case '【':
		return '】', bracketSquare
	case '(':
		return ')', bracketParen
	case '（':
		return '）', bracketParen
	case '{':
		return '}', bracketParen
	default:
		return 0, bracketNone
	}
}

func hasMatchingClose(rest string, openR, closeR, outerClose rune) bool {
	for _, r := range rest {
		switch r {
		case closeR:
			return true
		case openR:
			return false
		}
		if outerClose != 0 && r == outerClose {
			return false
		}
	}
	return false
}

func splitBlocks(doc *document, s string) {
	type frame struct {
		close rune
		kind  bracketKind
	}
	var buf [8]frame
	stack := buf[:0]
	curKind := func() bracketKind {
		if len(stack) == 0 {
			return bracketNone
		}
		return stack[len(stack)-1].kind
	}
	outerClose := func() rune {
		if len(stack) == 0 {
			return 0
		}
		return stack[len(stack)-1].close
	}

	segStart := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if closeR, kind := matchBracket(r); kind != bracketNone && hasMatchingClose(s[i+size:], r, closeR, outerClose()) {
			addBlock(doc, s, segStart, i, curKind())
			stack = append(stack, frame{close: closeR, kind: kind})
			i += size
			segStart = i
			continue
		}
		if len(stack) > 0 && r == stack[len(stack)-1].close {
			addBlock(doc, s, segStart, i, curKind())
			stack = stack[:len(stack)-1]
			i += size
			segStart = i
			continue
		}
		i += size
	}
	addBlock(doc, s, segStart, len(s), bracketNone)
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
		if b.Kind != ruleset.KindUnknown {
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
		if b.Kind != ruleset.KindUnknown {
			bi++
			continue
		}
		raw := b.Text
		var parts []subSpan
		segStart := 0
		hasExact := false

		for i := 0; i < len(raw); {
			if n := matchExactAt(raw, i, rules); n > 0 {
				leftEnd := i
				if leftEnd > segStart && raw[leftEnd-1] == '.' && (leftEnd-1 == segStart || raw[leftEnd-2] != '.') {
					leftEnd--
				}
				if st, ed, ok := trimSpan(raw, segStart, leftEnd); ok {
					parts = append(parts, subSpan{start: b.Start + st, end: b.Start + ed})
				}
				parts = append(parts, subSpan{
					start:   b.Start + i,
					end:     b.Start + i + n,
					splitBy: "exact",
				})
				i += n
				if i < len(raw) && raw[i] == '.' && (i+1 >= len(raw) || raw[i+1] != '.') {
					i++
				}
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
		if b.Kind != ruleset.KindUnknown || b.SplitBy == "exact" {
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
	best := 0
	for _, re := range rules.ExactNoiseRegex() {
		if loc := re.FindStringIndex(tail); loc != nil && loc[1] > best && hasExactBoundary(raw, i, i+loc[1]) {
			best = loc[1]
		}
	}
	for _, p := range rules.ExactPatterns() {
		if n := p.MatchPrefix(tail); n > best && hasExactBoundary(raw, i, i+n) {
			best = n
		}
	}
	for _, w := range rules.ExactWords() {
		if n, ok := hasPrefixFold(tail, w); ok && n > best && hasExactBoundary(raw, i, i+n) {
			best = n
			break
		}
	}
	return best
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
