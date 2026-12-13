package resolver

import (
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

type titleSegment struct {
	text     string
	tokStart int
	tokEnd   int
	dotMode  bool
}

// ExtractTitle 执行 Stage 4：定位标题区间、多语言切分与别名块补齐
func ExtractTitle(doc *lexer.Document, res *Result) {
	startBI := -1
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleGroup || b.Role == lexer.RoleNoise || b.Role == lexer.RoleAlias || b.Role == lexer.RoleEpisode {
			continue
		}
		if doc.BlockHasUnknown(bi) {
			startBI = bi
			break
		}
	}

	var segsBuf [6]titleSegment
	segs := segsBuf[:0]
	hasProtected := false

	if startBI >= 0 {
		first := &doc.Blocks[startBI]
		if first.Enclosed() {
			segs, hasProtected = collectSegmentsFromBlock(doc, startBI, segs)
			first.Role = lexer.RoleTitle
			for bi := startBI + 1; bi < len(doc.Blocks); bi++ {
				nb := &doc.Blocks[bi]
				if nb.Bracket != lexer.BracketSquare || nb.Role != lexer.RoleUnknown || !doc.BlockIsPureTitleOrSeason(bi) {
					break
				}
				var hp bool
				segs, hp = collectSegmentsFromBlock(doc, bi, segs)
				hasProtected = hasProtected || hp
				nb.Role = lexer.RoleTitle
			}
		} else {
			segs, hasProtected = collectSegmentsFromBlock(doc, startBI, segs)
			first.Role = lexer.RoleTitle
			// 自然跨越 1 个或多个修饰性圆括号（如 "(2024)(无修版) / English Title"）
			bi := startBI + 1
			for bi < len(doc.Blocks) {
				parenCount := 0
				for bi < len(doc.Blocks) && doc.Blocks[bi].Bracket == lexer.BracketParen {
					parenCount++
					bi++
				}
				if parenCount == 0 || bi >= len(doc.Blocks) || doc.Blocks[bi].Enclosed() {
					break
				}
				nextPlain := &doc.Blocks[bi]
				if !startsWithHardTitleSep(nextPlain.Raw) {
					break
				}
				var hp bool
				segs, hp = collectSegmentsFromBlock(doc, bi, segs)
				hasProtected = hasProtected || hp
				nextPlain.Role = lexer.RoleTitle
				bi++
			}
		}
	}

	// 若无显式分隔符且未命中受保护完整标题，基于预计算的 Token.Script 做单向脚本切换双语拆分
	if len(segs) == 1 && !hasProtected {
		if left, right, ok := splitSpaceBilingualTokens(doc, segs[0]); ok {
			assignTitleByLang(res, left)
			assignTitleByLang(res, right)
			goto afterAssign
		}
	}

	for _, seg := range segs {
		assignTitleByLang(res, seg.text)
	}

afterAssign:
	// {...} 辅助别名块仅补齐缺失语种
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role != lexer.RoleAlias {
			continue
		}
		for _, part := range splitAliasBlock(b.Raw) {
			assignTitleByLang(res, part)
		}
	}

	switch {
	case res.TitleZH != "":
		res.Title = res.TitleZH
	case res.TitleJP != "":
		res.Title = res.TitleJP
	case res.TitleEN != "":
		res.Title = res.TitleEN
	case len(segs) > 0:
		res.Title = segs[0].text
	}
}

func startsWithHardTitleSep(s string) bool {
	if s == "" {
		return false
	}
	if s[0] == '/' || s[0] == '|' {
		return true
	}
	if s[0] >= utf8.RuneSelf {
		r, _ := utf8.DecodeRuneInString(s)
		return r == '／' || r == '｜' || r == '❘' || r == '⯎'
	}
	return false
}

func collectSegmentsFromBlock(doc *lexer.Document, bi int, dst []titleSegment) ([]titleSegment, bool) {
	b := &doc.Blocks[bi]
	segStart, segEnd := -1, -1
	seenTitle, hasProtected := false, false

	flush := func() {
		if segStart >= 0 && segEnd >= segStart {
			rawSeg := doc.Cleaned[doc.Tokens[segStart].Start:doc.Tokens[segEnd].End]
			if b.DotMode && strings.IndexByte(rawSeg, '.') >= 0 {
				rawSeg = strings.ReplaceAll(rawSeg, ".", " ")
			}
			if rawSeg = lexer.TrimTitlePunct(rawSeg); rawSeg != "" {
				dst = append(dst, titleSegment{
					text:     rawSeg,
					tokStart: segStart,
					tokEnd:   segEnd,
					dotMode:  b.DotMode,
				})
			}
		}
		segStart, segEnd = -1, -1
	}

	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		tok := doc.Tokens[ti]
		if !seenTitle && tok.Kind == ruleset.KindNoise {
			continue
		}
		if tok.Kind.IsRightAnchor() {
			// 多语重复集数后紧跟 '|' 和另一语言标题（如 "A 09|B 09|C 09"）
			if tok.Kind == ruleset.KindEpisode && ti+1 < b.TokEnd &&
				doc.Tokens[ti+1].DelimPrev == lexer.DelimPipe && doc.Tokens[ti+1].Kind == ruleset.KindUnknown {
				flush()
				continue
			}
			break
		}
		if tok.Kind != ruleset.KindUnknown {
			flush()
			continue
		}
		if segStart >= 0 && isSegmentBreak(doc.Tokens[segEnd], tok) {
			flush()
		}
		if segStart < 0 {
			segStart = ti
		}
		segEnd = ti
		seenTitle = true
		if tok.Protected {
			hasProtected = true
		}
	}

	flush()
	return dst, hasProtected
}

func isSegmentBreak(prev, cur lexer.Token) bool {
	switch cur.DelimPrev {
	case lexer.DelimSlash, lexer.DelimPipe, lexer.DelimTilde:
		return true
	case lexer.DelimUnder:
		ps, cs := prev.Script.Kind, cur.Script.Kind
		return ((ps == lexer.ScriptCJK || ps == lexer.ScriptJP) && cs == lexer.ScriptLatin) ||
			(ps == lexer.ScriptLatin && (cs == lexer.ScriptCJK || cs == lexer.ScriptJP))
	}
	return cur.MultiSpace
}

// splitSpaceBilingualTokens 直接复用预计算的 Token.Script 做单向脚本切换双语拆分
func splitSpaceBilingualTokens(doc *lexer.Document, seg titleSegment) (string, string, bool) {
	if seg.tokEnd <= seg.tokStart {
		return "", "", false
	}

	count := seg.tokEnd - seg.tokStart + 1
	if count < 2 {
		return "", "", false
	}

	// 将每个 token 映射为双语切分用的二元脚本（CJK vs Latin vs Neutral）
	tokenBilingualScript := func(t lexer.Token) lexer.ScriptKind {
		cjk := t.Script.CJKCount()
		lat := int(t.Script.Latin)
		switch {
		case cjk > 0 && (lat == 0 || (cjk >= 2 && cjk > lat)):
			return lexer.ScriptCJK
		case lat > 0 && cjk == 0:
			return lexer.ScriptLatin
		default:
			return lexer.ScriptNeutral
		}
	}

	var firstScript lexer.ScriptKind
	splitTI, transitions := -1, 0
	for ti := seg.tokStart; ti <= seg.tokEnd; ti++ {
		tok := doc.Tokens[ti]
		// 仅在空格分隔边界处允许切换
		if ti > seg.tokStart && tok.DelimPrev != lexer.DelimSpace {
			// 非空格相连的词（如连字符或下划线）不视为双语切点，但仍参与脚本连续性检查
		}
		sc := tokenBilingualScript(tok)
		if sc == lexer.ScriptNeutral {
			continue
		}
		if firstScript == lexer.ScriptNeutral {
			firstScript = sc
			continue
		}
		if sc != firstScript {
			if transitions == 0 {
				if tok.DelimPrev != lexer.DelimSpace {
					return "", "", false
				}
				splitTI, transitions = ti, 1
			}
		} else if transitions > 0 {
			return "", "", false
		}
	}
	if transitions != 1 || splitTI <= seg.tokStart {
		return "", "", false
	}

	var cjkRunes, latinWords, latinLetters, latinDigits int
	latinAllUpper := true
	latinSingleCap := false
	for ti := seg.tokStart; ti <= seg.tokEnd; ti++ {
		tok := doc.Tokens[ti]
		isLatinSide := (firstScript == lexer.ScriptLatin && ti < splitTI) ||
			(firstScript != lexer.ScriptLatin && ti >= splitTI)
		if isLatinSide {
			if tokenBilingualScript(tok) == lexer.ScriptLatin {
				latinWords++
				latinLetters += int(tok.Script.Latin)
				latinDigits += int(tok.Script.Digits)
				if !tok.Script.AllUpper {
					latinAllUpper = false
				}
				if latinWords == 1 && len(tok.Text) > 0 && tok.Text[0] >= 'A' && tok.Text[0] <= 'Z' {
					latinSingleCap = true
				}
			}
		} else {
			cjkRunes += tok.Script.CJKCount()
		}
	}
	if cjkRunes < 2 {
		return "", "", false
	}
	validLatin := (latinWords >= 2 && latinLetters >= 4) ||
		(latinWords == 1 && latinLetters >= 6 && latinDigits == 0 && !latinAllUpper && latinSingleCap)
	if !validLatin {
		return "", "", false
	}

	leftRaw := doc.Cleaned[doc.Tokens[seg.tokStart].Start:doc.Tokens[splitTI-1].End]
	rightRaw := doc.Cleaned[doc.Tokens[splitTI].Start:doc.Tokens[seg.tokEnd].End]
	if seg.dotMode {
		if strings.IndexByte(leftRaw, '.') >= 0 {
			leftRaw = strings.ReplaceAll(leftRaw, ".", " ")
		}
		if strings.IndexByte(rightRaw, '.') >= 0 {
			rightRaw = strings.ReplaceAll(rightRaw, ".", " ")
		}
	}
	left := lexer.TrimTitlePunct(leftRaw)
	right := lexer.TrimTitlePunct(rightRaw)
	if left == "" || right == "" ||
		strings.Count(left, "「") != strings.Count(left, "」") ||
		strings.Count(left, "『") != strings.Count(left, "』") {
		return "", "", false
	}
	return left, right, true
}

func assignTitleByLang(res *Result, seg string) {
	if seg = lexer.TrimTitlePunct(seg); seg == "" {
		return
	}
	switch lexer.ClassifySegmentLanguage(seg) {
	case lexer.ScriptJP:
		if res.TitleJP == "" {
			res.TitleJP = seg
		}
	case lexer.ScriptCJK:
		if res.TitleZH == "" {
			res.TitleZH = seg
		}
	case lexer.ScriptLatin:
		if res.TitleEN == "" {
			res.TitleEN = seg
		}
	}
}

func splitAliasBlock(raw string) []string {
	var out []string
	start := 0
	for i := 0; i < len(raw); {
		if raw[i] == '|' || raw[i] == '/' {
			if seg := lexer.TrimTitlePunct(raw[start:i]); seg != "" {
				out = append(out, seg)
			}
			i++
			start = i
			continue
		}
		if raw[i] >= utf8.RuneSelf {
			r, sz := utf8.DecodeRuneInString(raw[i:])
			if r == '／' || r == '｜' || r == '❘' || r == '⯎' {
				if seg := lexer.TrimTitlePunct(raw[start:i]); seg != "" {
					out = append(out, seg)
				}
				i += sz
				start = i
				continue
			}
			i += sz
			continue
		}
		i++
	}
	if seg := lexer.TrimTitlePunct(raw[start:]); seg != "" {
		out = append(out, seg)
	}
	return out
}
