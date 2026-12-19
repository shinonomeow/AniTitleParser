package anititleparser

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

type bracketKind uint8

const (
	bracketNone   bracketKind = iota // 括号外裸文本
	bracketSquare                    // [] 或 【】
	bracketParen                     // () / （） / {}
)

type delimKind uint8

const (
	delimNone delimKind = iota
	delimSep            // 标题分段分隔符（/ | ~ 等）
	delimDash           // 独立连字符（" - "）
)

type confidence uint8

const (
	confNone       confidence = iota
	confWeak                  // 位置兜底组名、无标记纯数字集数
	confContextual            // 锚点后激活的括号外 weak 词
	confStrong                // 词典词、明确季/集正则
	confExplicit              // 扩展名容器、SxxExx、已知字幕组
)

// Block 表示扁平文档切片中的一个结构/词元单元，支持在任意阶段继续划分
type Block struct {
	Start     int
	End       int
	Text      string
	Bracket   bracketKind
	DelimPrev delimKind
	SplitBy   string
	Kind      ruleset.TokenKind
	Conf      confidence
}

func (b Block) enclosed() bool { return b.Bracket != bracketNone }

type subSpan struct {
	start     int
	end       int
	delimPrev delimKind
	splitBy   string
}

type document struct {
	cleaned string
	blocks  []Block
}

func newDocument(cleaned string) *document {
	return &document{cleaned: cleaned}
}

func (d *document) blockTexts() []string {
	out := make([]string, len(d.blocks))
	for i := range d.blocks {
		out[i] = d.blocks[i].Text
	}
	return out
}

func (d *document) setBlock(bi int, kind ruleset.TokenKind, conf confidence) {
	d.blocks[bi].Kind = kind
	d.blocks[bi].Conf = conf
}

// splitAt 将 blocks[bi] 原位替换为 parts 对应的新块列表，返回下一块下标
func (d *document) splitAt(bi int, parts []subSpan, defaultSplitBy string) int {
	orig := d.blocks[bi]
	if len(parts) == 0 {
		d.blocks = slices.Delete(d.blocks, bi, bi+1)
		return bi
	}
	repl := make([]Block, 0, len(parts))
	for i, p := range parts {
		if p.start >= p.end {
			continue
		}
		delim := p.delimPrev
		if i == 0 && delim == delimNone {
			delim = orig.DelimPrev
		}
		splitBy := p.splitBy
		if splitBy == "" {
			splitBy = defaultSplitBy
		}
		repl = append(repl, Block{
			Start:     p.start,
			End:       p.end,
			Text:      d.cleaned[p.start:p.end],
			Bracket:   orig.Bracket,
			DelimPrev: delim,
			SplitBy:   splitBy,
			Kind:      orig.Kind,
			Conf:      orig.Conf,
		})
	}
	d.blocks = slices.Replace(d.blocks, bi, bi+1, repl...)
	return bi + len(repl)
}

// unitRange 返回与 blocks[bi] 同属一个原始括号单元（或连续裸文本段）的下标区间 [start, end)
func (d *document) unitRange(bi int) (int, int) {
	br := d.blocks[bi].Bracket
	start := bi
	for start > 0 && d.sameUnitAdjacent(start-1, start, br) {
		start--
	}
	end := bi + 1
	for end < len(d.blocks) && d.sameUnitAdjacent(end-1, end, br) {
		end++
	}
	return start, end
}

func (d *document) sameUnitAdjacent(left, right int, br bracketKind) bool {
	if d.blocks[left].Bracket != br || d.blocks[right].Bracket != br {
		return false
	}
	if br == bracketNone {
		return true
	}
	gap := d.cleaned[d.blocks[left].End:d.blocks[right].Start]
	return !strings.ContainsAny(gap, "[]【】()（）{}")
}

func (d *document) rangeAllKind(start, end int, wantUnknown bool) bool {
	if start >= end {
		return false
	}
	for i := start; i < end; i++ {
		if (d.blocks[i].Kind == ruleset.KindUnknown) != wantUnknown {
			return false
		}
	}
	return true
}

func (d *document) rangeAllKnown(start, end int) bool   { return d.rangeAllKind(start, end, false) }
func (d *document) rangeAllUnknown(start, end int) bool { return d.rangeAllKind(start, end, true) }

func (d *document) rangeHasUnknown(start, end int) bool {
	return start < end && !d.rangeAllKnown(start, end)
}

// --- 字符与文字脚本工具 ---

type scriptKind uint8

const (
	scriptNeutral scriptKind = iota
	scriptCJK
	scriptJP
	scriptLatin
)

func classifyLanguage(s string) scriptKind {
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
		r, sz := utf8.DecodeRuneInString(s[i:])
		switch {
		case (r >= 0x3040 && r <= 0x309F) || (r >= 0x30A0 && r <= 0x30FF):
			kana++
		case (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF):
			han++
		}
		i += sz
	}
	switch {
	case kana >= 1:
		return scriptJP
	case han >= 2 || (han >= 1 && latin == 0):
		return scriptCJK
	case latin >= 2:
		return scriptLatin
	case han == 1:
		return scriptCJK
	case latin == 1:
		return scriptLatin
	default:
		return scriptNeutral
	}
}

func trimTitlePunct(s string, seps []string) string {
	for len(s) > 0 {
		if n := leadingTrimLen(s, seps); n > 0 {
			s = s[n:]
			continue
		}
		break
	}
	for len(s) > 0 {
		if n := trailingTrimLen(s, seps); n > 0 {
			s = s[:len(s)-n]
			continue
		}
		break
	}
	return s
}

func leadingTrimLen(s string, seps []string) int {
	b := s[0]
	if isTrimASCII(b) || (b == '-' && (len(s) == 1 || isSpaceByte(s[1]))) {
		return 1
	}
	if b >= utf8.RuneSelf {
		if r, sz := utf8.DecodeRuneInString(s); r == '★' || r == '　' {
			return sz
		}
	}
	for _, sep := range seps {
		if sep = strings.TrimSpace(sep); sep != "" && strings.HasPrefix(s, sep) {
			return len(sep)
		}
	}
	return 0
}

func trailingTrimLen(s string, seps []string) int {
	b := s[len(s)-1]
	if isTrimASCII(b) || (b == '-' && (len(s) == 1 || isSpaceByte(s[len(s)-2]))) {
		return 1
	}
	if b >= utf8.RuneSelf {
		if r, sz := utf8.DecodeLastRuneInString(s); r == '★' || r == '　' {
			return sz
		}
	}
	for _, sep := range seps {
		if sep = strings.TrimSpace(sep); sep != "" && strings.HasSuffix(s, sep) {
			return len(sep)
		}
	}
	return 0
}

func isTrimASCII(b byte) bool {
	switch b {
	case ' ', '\t', '\\', '~', '_', '+':
		return true
	default:
		return false
	}
}

func isASCIILetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }
func isASCIIDigit(b byte) bool  { return b >= '0' && b <= '9' }
func isASCIIAlnum(b byte) bool  { return isASCIILetter(b) || isASCIIDigit(b) }

func parseUint(s string) (int, bool) {
	if len(s) == 0 || len(s) > 9 {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if !isASCIIDigit(s[i]) {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, true
}
