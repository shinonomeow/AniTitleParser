package anititleparser

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// BlockRole 表示结构块角色
type BlockRole uint8

const (
	roleUnknown BlockRole = iota
	roleGroup
	roleTitle
	roleEpisode
	roleTech
	roleAlias // {...} 辅助别名块
	roleNoise
)

// Block 表示一级结构块（括号块或括号外裸文本）
type Block struct {
	Raw      string
	Start    int
	End      int
	Enclosed bool
	DotMode  bool
	OpenRune rune
	TokStart int
	TokEnd   int
	Role     BlockRole
}

// Token 表示二级词元
type Token struct {
	Text       string
	Start      int
	End        int
	DelimPrev  byte // 前置分隔符：' ', '/', '|', '_', '-', '+', '&', '~'
	MultiSpace bool // 前置分隔是否为 2 个及以上连续空格
	Protected  bool // 来自 rules.toml 的 patches.protect 原子短语
	Kind       TokenKind
}

type byteSpan struct {
	start int
	end   int
}

func cleanInput(s string) string {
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

func (p *Parser) stripExtension(s string) (string, string) {
	dot := strings.LastIndexByte(s, '.')
	if dot <= 0 || len(s)-dot-1 > 5 {
		return s, ""
	}
	if e, ok := p.rules.lookupDict(s[dot+1:]); ok && e.kind == kindContainer {
		return s[:dot], e.norm
	}
	return s, ""
}

func matchCloseRune(r rune) rune {
	switch r {
	case '[':
		return ']'
	case '【':
		return '】'
	case '(':
		return ')'
	case '（':
		return '）'
	case '{':
		return '}'
	default:
		return 0
	}
}

// findProtectedSpans 查找字符串中命中 patches.protect 的非重叠字节区间（按起始位置排序）
func (p *Parser) findProtectedSpans(s string) {
	p.protSpans = p.protSpans[:0]
	if len(p.rules.protect) == 0 {
		return
	}
	for _, phrase := range p.rules.protect {
		searchFrom := 0
		for searchFrom < len(s) {
			idx := strings.Index(s[searchFrom:], phrase)
			if idx < 0 {
				break
			}
			st := searchFrom + idx
			ed := st + len(phrase)
			if !overlapsAny(p.protSpans, st, ed) {
				p.protSpans = append(p.protSpans, byteSpan{start: st, end: ed})
			}
			searchFrom = ed
		}
	}
	if len(p.protSpans) > 1 {
		sort.Slice(p.protSpans, func(i, j int) bool {
			return p.protSpans[i].start < p.protSpans[j].start
		})
	}
}

func overlapsAny(spans []byteSpan, st, ed int) bool {
	for _, sp := range spans {
		if st < sp.end && ed > sp.start {
			return true
		}
	}
	return false
}

func (p *Parser) protectedSpanAt(pos int) (byteSpan, bool) {
	for _, sp := range p.protSpans {
		if pos == sp.start {
			return sp, true
		}
		if pos < sp.start {
			break
		}
	}
	return byteSpan{}, false
}

// tokenize 执行两级词法切分（Block + Token），尊重 protectedSpans
func (p *Parser) tokenize(s string) {
	p.blocks = p.blocks[:0]
	p.tokens = p.tokens[:0]
	p.findProtectedSpans(s)

	n := len(s)
	i := 0
	plainStart := 0

	flushPlain := func(end int) {
		st := plainStart
		for st < end && (s[st] == ' ' || s[st] == '\t') {
			st++
		}
		for end > st && (s[end-1] == ' ' || s[end-1] == '\t') {
			end--
		}
		if st < end {
			p.blocks = append(p.blocks, Block{
				Raw:      s[st:end],
				Start:    st,
				End:      end,
				Enclosed: false,
			})
		}
	}

	for i < n {
		// 跳过受保护短语内部，防止短语中的括号（如 用【循环利息】...）被拆成独立块
		if sp, ok := p.protectedSpanAt(i); ok {
			i = sp.end
			continue
		}

		r, sz := utf8.DecodeRuneInString(s[i:])
		closeR := matchCloseRune(r)
		if closeR == 0 {
			i += sz
			continue
		}

		// 查找匹配的闭括号（支持同类型嵌套，忽略块内异类括号如 [第1071集 推理秀（前篇）]）
		openR := r
		depth := 1
		j := i + sz
		closePos, closeEnd := -1, -1
		for j < n {
			if sp, ok := p.protectedSpanAt(j); ok {
				j = sp.end
				continue
			}
			rj, szj := utf8.DecodeRuneInString(s[j:])
			if rj == openR {
				depth++
			} else if rj == closeR {
				depth--
				if depth == 0 {
					closePos = j
					closeEnd = j + szj
					break
				}
			}
			j += szj
		}
		if closePos == -1 {
			i += sz
			continue
		}

		flushPlain(i)

		inSt, inEd := i+sz, closePos
		for inSt < inEd && (s[inSt] == ' ' || s[inSt] == '\t') {
			inSt++
		}
		for inEd > inSt && (s[inEd-1] == ' ' || s[inEd-1] == '\t') {
			inEd--
		}
		if inSt < inEd {
			normOpen := openR
			switch openR {
			case '【':
				normOpen = '['
			case '（':
				normOpen = '('
			}
			role := roleUnknown
			if normOpen == '{' {
				role = roleAlias
			}
			p.blocks = append(p.blocks, Block{
				Raw:      s[inSt:inEd],
				Start:    inSt,
				End:      inEd,
				Enclosed: true,
				OpenRune: normOpen,
				Role:     role,
			})
		}

		i = closeEnd
		plainStart = closeEnd
	}
	flushPlain(n)

	for bi := range p.blocks {
		b := &p.blocks[bi]
		b.TokStart = len(p.tokens)
		p.tokenizeBlock(b)
		b.TokEnd = len(p.tokens)
	}
}

func isDotSeparatedStyle(raw string, enclosed bool) bool {
	if strings.IndexByte(raw, ' ') >= 0 {
		return false
	}
	if _, isDate := parseReleaseDate(raw); isDate {
		return false
	}
	dots := strings.Count(raw, ".")
	if enclosed {
		return dots >= 2
	}
	return dots >= 3
}

func (p *Parser) tokenizeBlock(b *Block) {
	raw := b.Raw
	base := b.Start
	dotMode := isDotSeparatedStyle(raw, b.Enclosed)
	b.DotMode = dotMode

	n := len(raw)
	i := 0
	tokStart := -1
	var pendingDelim byte
	spaceCount := 0

	emitToken := func(end int, protected bool) {
		if tokStart < 0 || tokStart >= end {
			tokStart = -1
			return
		}
		delim := pendingDelim
		if delim == 0 && spaceCount > 0 {
			delim = ' '
		}
		p.tokens = append(p.tokens, Token{
			Text:       raw[tokStart:end],
			Start:      base + tokStart,
			End:        base + end,
			DelimPrev:  delim,
			MultiSpace: delim == ' ' && spaceCount >= 2,
			Protected:  protected,
		})
		tokStart = -1
		pendingDelim = 0
		spaceCount = 0
	}

	setDelim := func(d byte) {
		if pendingDelim == 0 || pendingDelim == ' ' {
			pendingDelim = d
		}
		spaceCount = 0
	}

	for i < n {
		// 命中受保护短语：直接作为不可拆分的原子词元输出
		if sp, ok := p.protectedSpanAt(base + i); ok && sp.end <= base+n {
			emitToken(i, false)
			tokStart = i
			relEnd := sp.end - base
			emitToken(relEnd, true)
			i = relEnd
			continue
		}

		c := raw[i]
		if c < utf8.RuneSelf {
			switch c {
			case ' ', '\t':
				emitToken(i, false)
				spaceCount++
				i++
			case '/':
				// 保护分数写法（如 1/2）
				if i > 0 && i+1 < n && isASCIIDigit(raw[i-1]) && isASCIIDigit(raw[i+1]) {
					if tokStart < 0 {
						tokStart = i
					}
					i++
					continue
				}
				emitToken(i, false)
				setDelim('/')
				i++
			case '|', '+', '&', '_':
				emitToken(i, false)
				setDelim(c)
				i++
			case '~':
				if i > 0 && i+1 < n && isASCIIDigit(raw[i-1]) && isASCIIDigit(raw[i+1]) {
					if tokStart < 0 {
						tokStart = i
					}
					i++
					continue
				}
				emitToken(i, false)
				setDelim('~')
				i++
			case '-':
				prevSp := i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t'
				nextSp := i+1 >= n || raw[i+1] == ' ' || raw[i+1] == '\t'
				if (prevSp && nextSp) || (prevSp && i+1 < n && isASCIIDigit(raw[i+1]) && tokStart < 0) {
					emitToken(i, false)
					setDelim('-')
					i++
					continue
				}
				if tokStart < 0 {
					tokStart = i
				}
				i++
			case '.':
				if dotMode && !isProtectedDot(raw, i) {
					emitToken(i, false)
					setDelim(' ')
					i++
					continue
				}
				if tokStart < 0 {
					tokStart = i
				}
				i++
			default:
				if tokStart < 0 {
					tokStart = i
				}
				i++
			}
			continue
		}

		r, sz := utf8.DecodeRuneInString(raw[i:])
		switch r {
		case '　':
			emitToken(i, false)
			spaceCount++
		case '／':
			emitToken(i, false)
			setDelim('/')
		case '★':
			emitToken(i, false)
			setDelim('|')
		case '。', '！', '？':
			// 句末标点归属左词尾；若后紧跟非空白字符（如 死了。Season 2 / 出现了！第二季）则自然断词
			if tokStart < 0 {
				tokStart = i
			}
			if i+sz < n && raw[i+sz] != ' ' && raw[i+sz] != '\t' {
				emitToken(i+sz, false)
				spaceCount = 1
			}
		default:
			if tokStart < 0 {
				tokStart = i
			}
		}
		i += sz
	}

	emitToken(n, false)
}

func isProtectedDot(raw string, i int) bool {
	if i <= 0 || i+1 >= len(raw) {
		return false
	}
	prev, next := raw[i-1], raw[i+1]
	// 保护 H.264 / H.265 / X.264 / X.265
	if (prev == 'H' || prev == 'h' || prev == 'X' || prev == 'x') &&
		i+3 < len(raw) && raw[i+1] == '2' && raw[i+2] == '6' && (raw[i+3] == '4' || raw[i+3] == '5') {
		return true
	}
	// 保护短小数（如 2.0 / 5.1 / 17.5），不误合 S01E28.1080p
	if isASCIIDigit(prev) && isASCIIDigit(next) {
		l := i - 1
		for l >= 0 && isASCIIDigit(raw[l]) {
			l--
		}
		r := i + 1
		for r < len(raw) && isASCIIDigit(raw[r]) {
			r++
		}
		lCnt, rCnt := i-1-l, r-(i+1)
		leftOK := lCnt >= 1 && lCnt <= 3 && (l < 0 || raw[l] == '.' || raw[l] == ' ' || raw[l] == '-' || raw[l] == '_')
		rightOK := rCnt >= 1 && rCnt <= 3 && (r >= len(raw) || raw[r] == '.' || raw[r] == ' ' || raw[r] == '-' || raw[r] == '_')
		return leftOK && rightOK
	}
	return false
}
