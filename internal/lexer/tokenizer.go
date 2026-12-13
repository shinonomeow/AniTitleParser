package lexer

import (
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// Tokenize 执行两级词法切分（Block + Token），尊重 rules 中的原子保护短语
func Tokenize(doc *Document, s string, rules *ruleset.Compiled) {
	findProtectedSpans(doc, s, rules)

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
			doc.Blocks = append(doc.Blocks, Block{
				Raw:     s[st:end],
				Start:   st,
				End:     end,
				Bracket: BracketNone,
			})
		}
	}

	for i < n {
		if sp, ok := protectedSpanAt(doc.ProtSpans, i); ok {
			i = sp.End
			continue
		}

		r, sz := utf8.DecodeRuneInString(s[i:])
		closeR, bKind, fullWidth := matchOpenBracket(r)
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
			if sp, ok := protectedSpanAt(doc.ProtSpans, j); ok {
				j = sp.End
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

		// 内嵌在中文词句中间的强调括号（如 用【循环利息】强制收回借出的魔力）归属标题文本，不拆分为独立元信息块
		if openR == '【' && i > 0 && closeEnd < n {
			prevR, _ := utf8.DecodeLastRuneInString(s[:i])
			nextR, _ := utf8.DecodeRuneInString(s[closeEnd:])
			if (IsHan(prevR) || IsKana(prevR)) && (IsHan(nextR) || IsKana(nextR)) {
				i = closeEnd
				continue
			}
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
			role := RoleUnknown
			if bKind == BracketBrace {
				role = RoleAlias
			}
			doc.Blocks = append(doc.Blocks, Block{
				Raw:       s[inSt:inEd],
				Start:     inSt,
				End:       inEd,
				Bracket:   bKind,
				FullWidth: fullWidth,
				Role:      role,
			})
		}

		i = closeEnd
		plainStart = closeEnd
	}
	flushPlain(n)

	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		b.TokStart = len(doc.Tokens)
		tokenizeBlock(doc, bi, b)
		b.TokEnd = len(doc.Tokens)
	}
}

func matchOpenBracket(r rune) (closeR rune, kind BracketKind, fullWidth bool) {
	switch r {
	case '[':
		return ']', BracketSquare, false
	case '【':
		return '】', BracketSquare, true
	case '(':
		return ')', BracketParen, false
	case '（':
		return '）', BracketParen, true
	case '{':
		return '}', BracketBrace, false
	default:
		return 0, BracketNone, false
	}
}

// findProtectedSpans 使用按首字节分组的索引线性扫描非重叠受保护区间
func findProtectedSpans(doc *Document, s string, rules *ruleset.Compiled) {
	doc.ProtSpans = doc.ProtSpans[:0]
	if !rules.HasProtect() {
		return
	}
	for i := 0; i < len(s); {
		if mLen, ok := rules.MatchProtectedAt(s, i); ok {
			doc.ProtSpans = append(doc.ProtSpans, ByteSpan{Start: i, End: i + mLen})
			i += mLen
			continue
		}
		i++
	}
}

func protectedSpanAt(spans []ByteSpan, pos int) (ByteSpan, bool) {
	for _, sp := range spans {
		if pos == sp.Start {
			return sp, true
		}
		if pos < sp.Start {
			break
		}
	}
	return ByteSpan{}, false
}

func isDotSeparatedStyle(raw string, enclosed bool) bool {
	if strings.IndexByte(raw, ' ') >= 0 {
		return false
	}
	if _, isDate := IsReleaseDateFormat(raw); isDate {
		return false
	}
	dots := strings.Count(raw, ".")
	if enclosed {
		return dots >= 2
	}
	return dots >= 3
}

func tokenizeBlock(doc *Document, blockIdx int, b *Block) {
	raw := b.Raw
	base := b.Start
	dotMode := isDotSeparatedStyle(raw, b.Enclosed())
	b.DotMode = dotMode

	n := len(raw)
	i := 0
	tokStart := -1
	var pendingDelim DelimKind
	spaceCount := 0

	emitToken := func(end int, protected bool) {
		if tokStart < 0 || tokStart >= end {
			tokStart = -1
			return
		}
		delim := pendingDelim
		if delim == DelimNone && spaceCount > 0 {
			delim = DelimSpace
		}
		text := raw[tokStart:end]
		doc.Tokens = append(doc.Tokens, Token{
			Text:       text,
			Start:      base + tokStart,
			End:        base + end,
			BlockIdx:   blockIdx,
			DelimPrev:  delim,
			MultiSpace: delim == DelimSpace && spaceCount >= 2,
			Protected:  protected,
			Script:     AnalyzeScript(text),
		})
		tokStart = -1
		pendingDelim = DelimNone
		spaceCount = 0
	}

	setDelim := func(d DelimKind) {
		if pendingDelim == DelimNone || pendingDelim == DelimSpace {
			pendingDelim = d
		}
		spaceCount = 0
	}

	for i < n {
		if sp, ok := protectedSpanAt(doc.ProtSpans, base+i); ok && sp.End <= base+n {
			emitToken(i, false)
			tokStart = i
			relEnd := sp.End - base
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
				if i > 0 && i+1 < n && IsASCIIDigit(raw[i-1]) && IsASCIIDigit(raw[i+1]) {
					if tokStart < 0 {
						tokStart = i
					}
					i++
					continue
				}
				emitToken(i, false)
				setDelim(DelimSlash)
				i++
			case '|':
				emitToken(i, false)
				setDelim(DelimPipe)
				i++
			case '+':
				emitToken(i, false)
				setDelim(DelimPlus)
				i++
			case '&':
				emitToken(i, false)
				setDelim(DelimAmp)
				i++
			case '_':
				emitToken(i, false)
				setDelim(DelimUnder)
				i++
			case '~':
				if i > 0 && i+1 < n && IsASCIIDigit(raw[i-1]) && IsASCIIDigit(raw[i+1]) {
					if tokStart < 0 {
						tokStart = i
					}
					i++
					continue
				}
				emitToken(i, false)
				setDelim(DelimTilde)
				i++
			case '-':
				prevSp := i == 0 || raw[i-1] == ' ' || raw[i-1] == '\t'
				nextSp := i+1 >= n || raw[i+1] == ' ' || raw[i+1] == '\t'
				if (prevSp && nextSp) || (prevSp && i+1 < n && IsASCIIDigit(raw[i+1]) && tokStart < 0) {
					emitToken(i, false)
					setDelim(DelimDash)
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
					setDelim(DelimSpace)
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
		case '／', '⯎':
			emitToken(i, false)
			setDelim(DelimSlash)
		case '｜', '❘':
			emitToken(i, false)
			setDelim(DelimPipe)
		case '★':
			// 仅当 ★ 位于块首尾或紧邻空白时视为分隔符（如 ★04月新番★）；紧贴词内部的 ★（如 魔法★探险家）保留为标题字符
			if i == 0 || i+sz == n || raw[i-1] == ' ' || raw[i-1] == '\t' || raw[i+sz] == ' ' || raw[i+sz] == '\t' {
				emitToken(i, false)
				setDelim(DelimPipe)
			} else if tokStart < 0 {
				tokStart = i
			}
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
	if IsASCIIDigit(prev) && IsASCIIDigit(next) {
		l := i - 1
		for l >= 0 && IsASCIIDigit(raw[l]) {
			l--
		}
		r := i + 1
		for r < len(raw) && IsASCIIDigit(raw[r]) {
			r++
		}
		lCnt, rCnt := i-1-l, r-(i+1)
		leftOK := lCnt >= 1 && lCnt <= 3 && (l < 0 || raw[l] == '.' || raw[l] == ' ' || raw[l] == '-' || raw[l] == '_')
		rightOK := rCnt >= 1 && rCnt <= 3 && (r >= len(raw) || raw[r] == '.' || raw[r] == ' ' || raw[r] == '-' || raw[r] == '_')
		return leftOK && rightOK
	}
	return false
}
