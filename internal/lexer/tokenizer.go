package lexer

import (
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// Tokenize 两级切分：先按括号切成块（Block），再把每个块切成词元（Token）
func Tokenize(doc *Document, s string, rules *ruleset.Compiled) {
	splitBlocks(doc, s)
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		b.TokStart = len(doc.Tokens)
		splitTokens(doc, bi, rules.Separators())
		b.TokEnd = len(doc.Tokens)
	}
}

// --- 第一级：按括号切块 ---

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

// --- 第二级：块内切词元 ---

// splitTokens 按空白与分隔符切词元，并记录每个词元前面是什么分隔符
func splitTokens(doc *Document, bi int, separators []string) {
	b := &doc.Blocks[bi]
	b.DotMode = isDotStyle(b.Raw, b.Enclosed())
	raw := b.Raw

	start := -1        // 当前词元起点，-1 表示不在词元中
	delim := DelimNone // 当前词元前的分隔符
	spaces := 0        // 当前词元前的连续空白数
	emit := func(end int) {
		if start >= 0 && start < end {
			d := delim
			if d == DelimNone && spaces > 0 {
				d = DelimSpace
			}
			text := raw[start:end]
			doc.Tokens = append(doc.Tokens, Token{
				Text: text, Start: b.Start + start, End: b.Start + end, BlockIdx: bi,
				DelimPrev: d, MultiSpace: d == DelimSpace && spaces >= 2,
				Script: AnalyzeScript(text),
			})
			delim, spaces = DelimNone, 0
		}
		start = -1
	}

	for i := 0; i < len(raw); {
		if n := separatorAt(raw, i, separators); n > 0 {
			emit(i)
			delim, spaces = DelimSep, 0
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(raw[i:])
		if strings.ContainsRune("。！？", r) {
			// 句末标点留在左边的词里，并结束这个词（"死了。Season 2" 拆成 "死了。" 和 "Season"）
			if start < 0 {
				start = i
			}
			i += size
			emit(i)
			spaces = 1
			continue
		}
		switch d := delimiterAt(raw, i, r, start >= 0, b.DotMode); d {
		case DelimNone: // 普通字符
			if start < 0 {
				start = i
			}
		case DelimSpace:
			emit(i)
			spaces++
		default:
			emit(i)
			if delim == DelimNone {
				delim = d
			}
			spaces = 0
		}
		i += size
	}
	emit(len(raw))
}

// separatorAt 位置 i 是否以某个分隔符开头，返回其长度（0 表示不是）。
// 夹在两个数字之间的 "/" 是分数（乱马 1/2），不算分隔符
func separatorAt(raw string, i int, separators []string) int {
	for _, sep := range separators {
		if strings.HasPrefix(raw[i:], sep) {
			if sep == "/" && betweenDigits(raw, i) {
				return 0
			}
			return len(sep)
		}
	}
	return 0
}

// delimiterAt 判断位置 i 的字符 r 是否是分隔符，返回分隔符类型（DelimNone 表示普通字符）
func delimiterAt(raw string, i int, r rune, inToken, dotMode bool) DelimKind {
	switch r {
	case ' ', '\t', '　':
		return DelimSpace
	case '_':
		return DelimUnder
	case '+', '&':
		return DelimOther
	case '~':
		if betweenDigits(raw, i) { // 01~12 保持为一个词元
			return DelimNone
		}
		return DelimTilde
	case '-':
		// 只有独立的 " - " 或 " -05" 才是分隔符；WEB-DL、Re-Zero 里的连字符属于词内
		if i > 0 && !isSpace(raw[i-1]) {
			return DelimNone
		}
		if i+1 >= len(raw) || isSpace(raw[i+1]) || (!inToken && IsASCIIDigit(raw[i+1])) {
			return DelimDash
		}
	case '.':
		// 点分隔风格（Title.S01E01.1080p）里点号当空格，但保留 H.264 与 5.1 / 17.5 这类小数
		if dotMode && !keepDot(raw, i) {
			return DelimSpace
		}
	}
	return DelimNone
}

// isDotStyle 是否为 BT 常见的点分隔风格：没有空格，点号足够多（且不是日期）
func isDotStyle(raw string, enclosed bool) bool {
	if strings.Contains(raw, " ") {
		return false
	}
	if _, isDate := IsReleaseDateFormat(raw); isDate {
		return false
	}
	if enclosed {
		return strings.Count(raw, ".") >= 2
	}
	return strings.Count(raw, ".") >= 3
}

// keepDot 点号是否属于词内：
//   - H.264 / x.265
//   - 独立的短小数 2.0 / 17.5：点两边都是纯数字，左边数字前不是字母，右边 1~2 位数字后也不是字母
//     （所以 E28.1080p、H264.10bit 会被拆开）
func keepDot(raw string, i int) bool {
	if i == 0 || i+1 >= len(raw) || !IsASCIIDigit(raw[i+1]) {
		return false
	}
	switch raw[i-1] {
	case 'H', 'h', 'X', 'x':
		return true
	}
	left := i
	for left > 0 && IsASCIIDigit(raw[left-1]) {
		left--
	}
	right := i + 1
	for right < len(raw) && IsASCIIDigit(raw[right]) {
		right++
	}
	return left < i && (left == 0 || !IsASCIILetter(raw[left-1])) &&
		right-i-1 <= 2 && (right == len(raw) || !IsASCIILetter(raw[right]))
}

func betweenDigits(s string, i int) bool {
	return i > 0 && i+1 < len(s) && IsASCIIDigit(s[i-1]) && IsASCIIDigit(s[i+1])
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' }
