package lexer

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// Tokenize 两步切分：
//  1. 按括号切块（Block）
//  2. 从非块级噪声的块内提取可精确匹配的正则与词条，切分成独立词元（Token）
func Tokenize(doc *Document, s string, rules *ruleset.Compiled) {
	SplitBlocks(doc, s)
	TokenizeBlocks(doc, rules)
}

// SplitBlocks 第一步：按括号（[] 【】 () （） {}）做纯结构切块，不依赖任何规则
func SplitBlocks(doc *Document, s string) {
	splitBlocks(doc, s)
}

// TokenizeBlocks 第二步：用选定的规则对每个块执行块内精确提取切词
func TokenizeBlocks(doc *Document, rules *ruleset.Compiled) {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		b.TokStart = len(doc.Tokens)
		splitExact(doc, bi, rules)
		b.TokEnd = len(doc.Tokens)
	}
}

var brackets = map[rune]struct {
	close rune
	kind  BracketKind
}{
	'[': {']', BracketSquare},
	'【': {'】', BracketSquare},
	'(': {')', BracketParen},
	'（': {'）', BracketParen},
	'{': {'}', BracketBrace},
}

// splitBlocks 括号内的内容各成一块，括号之间的裸文本也各成一块
func splitBlocks(doc *Document, s string) {
	plainStart := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		br, isOpen := brackets[r]
		if !isOpen {
			i += size
			continue
		}
		closePos, ok := findClose(s, i+size, r, br.close)
		if !ok {
			i += size
			continue
		}
		addBlock(doc, s, plainStart, i, BracketNone)
		addBlock(doc, s, i+size, closePos, br.kind)
		_, closeSize := utf8.DecodeRuneInString(s[closePos:])
		i = closePos + closeSize
		plainStart = i
	}
	addBlock(doc, s, plainStart, len(s), BracketNone)
}

// findClose 找与开括号配对的闭括号（同类括号可嵌套）
func findClose(s string, from int, open, close rune) (int, bool) {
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

func addBlock(doc *Document, s string, start, end int, kind BracketKind) {
	for start < end && isSpace(s[start]) {
		start++
	}
	for end > start && isSpace(s[end-1]) {
		end--
	}
	if start >= end {
		return
	}
	role := RoleUnknown
	if kind == BracketBrace {
		role = RoleAlias // {...} 是别名块
	}
	doc.Blocks = append(doc.Blocks, Block{Raw: s[start:end], Start: start, End: end, Bracket: kind, Role: role})
}

// splitExact 从块内提取可精确匹配的正则与字面词条（正则优先于字面词），前后剩余部分各自成词元
func splitExact(doc *Document, bi int, rules *ruleset.Compiled) {
	b := &doc.Blocks[bi]
	raw := b.Raw
	if b.Enclosed() && rules.IsNoiseBlock(raw) {
		addToken(doc, bi, b.Start, raw, 0, len(raw))
		return
	}

	low := strings.ToLower(raw)
	if len(low) != len(raw) {
		addToken(doc, bi, b.Start, raw, 0, len(raw))
		return
	}

	extractRegex := rules.ExtractRegex()
	exactWords := rules.ExactWords()

	plainStart := 0
	for i := 0; i < len(raw); {
		if n := matchExtractAt(raw, low, i, extractRegex, exactWords); n > 0 {
			addToken(doc, bi, b.Start, raw, plainStart, i)
			addToken(doc, bi, b.Start, raw, i, i+n)
			i += n
			plainStart = i
			continue
		}
		_, size := utf8.DecodeRuneInString(raw[i:])
		i += size
	}
	addToken(doc, bi, b.Start, raw, plainStart, len(raw))
}

// matchExtractAt 在位置 i 依次尝试精确正则与精确词条（ASCII 端需满足字母/数字边界）
func matchExtractAt(raw, low string, i int, extractRegex []*regexp.Regexp, exactWords []string) int {
	for _, re := range extractRegex {
		loc := re.FindStringIndex(raw[i:])
		if loc == nil || loc[1] == 0 {
			continue
		}
		if hasBoundary(raw, i, i+loc[1]) {
			return loc[1]
		}
	}
	for _, w := range exactWords {
		if strings.HasPrefix(low[i:], w) && hasBoundary(low, i, i+len(w)) {
			return len(w)
		}
	}
	return 0
}

func hasBoundary(s string, start, end int) bool {
	if isASCIIAlnum(s[start]) && start > 0 && isASCIIAlnum(s[start-1]) {
		return false
	}
	if isASCIIAlnum(s[end-1]) && end < len(s) && isASCIIAlnum(s[end]) {
		return false
	}
	return true
}

func addToken(doc *Document, bi, blockStart int, raw string, start, end int) {
	for start < end && isSpace(raw[start]) {
		start++
	}
	for end > start && isSpace(raw[end-1]) {
		end--
	}
	if start >= end {
		return
	}
	text := raw[start:end]
	doc.Tokens = append(doc.Tokens, Token{
		Text:     text,
		Start:    blockStart + start,
		End:      blockStart + end,
		BlockIdx: bi,
		Script:   AnalyzeScript(text),
	})
}

func isSpace(b byte) bool      { return b == ' ' || b == '\t' }
func isASCIIAlnum(b byte) bool { return IsASCIILetter(b) || IsASCIIDigit(b) }
