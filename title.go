package anititleparser

import (
	"strings"
	"unicode/utf8"
)

// extractTitle 执行 Pass 5：定位标题区间、多语言切分与归类
func (p *Parser) extractTitle(full string, meta *Metadata) {
	startBI := -1
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if b.Role == roleGroup || b.Role == roleNoise || b.Role == roleAlias || b.Role == roleEpisode {
			continue
		}
		if p.blockHasUnknown(b) {
			startBI = bi
			break
		}
	}

	var segs []string
	hasProtected := false
	if startBI >= 0 {
		first := &p.blocks[startBI]
		if first.Enclosed {
			segs, hasProtected = p.collectSegmentsFromBlock(full, first, segs)
			first.Role = roleTitle
			for bi := startBI + 1; bi < len(p.blocks); bi++ {
				nb := &p.blocks[bi]
				if !nb.Enclosed || nb.OpenRune != '[' || nb.Role != roleUnknown || !p.blockIsPureTitleOrSeason(nb) {
					break
				}
				var hp bool
				segs, hp = p.collectSegmentsFromBlock(full, nb, segs)
				hasProtected = hasProtected || hp
				nb.Role = roleTitle
			}
		} else {
			segs, hasProtected = p.collectSegmentsFromBlock(full, first, segs)
			first.Role = roleTitle
			// 若紧跟圆括号标签/年份后又接以 '/' 开头的另一语言标题块（如 "(无修版) / Dark Summoner..."）
			for bi := startBI + 1; bi+1 < len(p.blocks); bi += 2 {
				paren, nextPlain := &p.blocks[bi], &p.blocks[bi+1]
				if !paren.Enclosed || paren.OpenRune != '(' || nextPlain.Enclosed {
					break
				}
				if !strings.HasPrefix(nextPlain.Raw, "/") && !strings.HasPrefix(nextPlain.Raw, "／") {
					break
				}
				var hp bool
				segs, hp = p.collectSegmentsFromBlock(full, nextPlain, segs)
				hasProtected = hasProtected || hp
				nextPlain.Role = roleTitle
			}
		}
	}

	// 若无显式分隔符且未命中受保护完整标题，尝试按空格上的单向脚本切换拆双语
	if len(segs) == 1 && !hasProtected {
		if left, right, ok := splitSpaceBilingual(segs[0]); ok {
			segs = []string{left, right}
		}
	}

	for _, seg := range segs {
		assignTitleByLang(meta, seg)
	}

	// 若存在 {...} 辅助别名块，仅补齐缺失语种
	for bi := range p.blocks {
		b := &p.blocks[bi]
		if b.Role != roleAlias {
			continue
		}
		for _, part := range splitAliasBlock(b.Raw) {
			assignTitleByLang(meta, part)
		}
	}

	switch {
	case meta.TitleZH != "":
		meta.Title = meta.TitleZH
	case meta.TitleJP != "":
		meta.Title = meta.TitleJP
	case meta.TitleEN != "":
		meta.Title = meta.TitleEN
	case len(segs) > 0:
		meta.Title = segs[0]
	}
}

func (p *Parser) blockHasUnknown(b *Block) bool {
	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		if p.tokens[ti].Kind == kindUnknown {
			return true
		}
	}
	return false
}

func (p *Parser) blockIsPureTitleOrSeason(b *Block) bool {
	hasUnk := false
	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		k := p.tokens[ti].Kind
		if k == kindUnknown {
			hasUnk = true
		} else if k != kindSeason {
			return false
		}
	}
	return hasUnk
}

func (p *Parser) collectSegmentsFromBlock(full string, b *Block, dst []string) ([]string, bool) {
	segStart, segEnd := -1, -1
	seenTitle, hasProtected := false, false

	flush := func() {
		if segStart >= 0 && segEnd >= segStart {
			rawSeg := full[p.tokens[segStart].Start:p.tokens[segEnd].End]
			if b.DotMode && strings.IndexByte(rawSeg, '.') >= 0 {
				rawSeg = strings.ReplaceAll(rawSeg, ".", " ")
			}
			if rawSeg = trimTitlePunct(rawSeg); rawSeg != "" {
				dst = append(dst, rawSeg)
			}
		}
		segStart, segEnd = -1, -1
	}

	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		tok := p.tokens[ti]
		if !seenTitle && tok.Kind == kindNoise {
			continue
		}
		if tok.Kind.isRightAnchor() {
			if tok.Kind == kindEpisode && ti+1 < b.TokEnd &&
				p.tokens[ti+1].DelimPrev == '|' && p.tokens[ti+1].Kind == kindUnknown {
				flush()
				continue
			}
			break
		}
		if tok.Kind != kindUnknown {
			flush()
			continue
		}
		if segStart >= 0 && isSegmentBreak(p.tokens[segEnd], tok) {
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

func isSegmentBreak(prev, cur Token) bool {
	switch cur.DelimPrev {
	case '/', '|', '~':
		return true
	case '_':
		ps, cs := classifyWordScript(prev.Text), classifyWordScript(cur.Text)
		return ((ps == scriptCJK || ps == scriptJP) && cs == scriptLatin) ||
			(ps == scriptLatin && (cs == scriptCJK || cs == scriptJP))
	}
	return cur.MultiSpace
}

type wordSpan struct {
	start, end int
	script     scriptKind
	letters    int
	digits     int
	cjkCnt     int
	allUpper   bool
}

// splitSpaceBilingual 对无显式分隔符的单段标题做单向脚本切换双语拆分
func splitSpaceBilingual(s string) (string, string, bool) {
	if strings.IndexByte(s, ' ') < 0 {
		return "", "", false
	}
	var wordsBuf [16]wordSpan
	words := wordsBuf[:0]
	for i := 0; i < len(s); {
		for i < len(s) && s[i] == ' ' {
			i++
		}
		if i >= len(s) {
			break
		}
		st := i
		for i < len(s) && s[i] != ' ' {
			i++
		}
		words = append(words, analyzeWordSpan(s, st, i))
	}
	if len(words) < 2 {
		return "", "", false
	}

	var firstScript scriptKind
	splitIdx, transitions := -1, 0
	for idx, w := range words {
		if w.script == scriptNeutral {
			continue
		}
		if firstScript == scriptNeutral {
			firstScript = w.script
			continue
		}
		if w.script != firstScript {
			if transitions == 0 {
				splitIdx, transitions = idx, 1
			}
		} else if transitions > 0 {
			return "", "", false
		}
	}
	if transitions != 1 || splitIdx <= 0 {
		return "", "", false
	}

	var cjkRunes, latinWords, latinLetters, latinDigits int
	latinAllUpper := true
	for idx, w := range words {
		isLatin := (firstScript == scriptLatin && idx < splitIdx) || (firstScript != scriptLatin && idx >= splitIdx)
		if isLatin {
			if w.script == scriptLatin {
				latinWords++
				latinLetters += w.letters
				latinDigits += w.digits
				if !w.allUpper {
					latinAllUpper = false
				}
			}
		} else {
			cjkRunes += w.cjkCnt
		}
	}
	if cjkRunes < 2 {
		return "", "", false
	}
	validLatin := (latinWords >= 2 && latinLetters >= 4) ||
		(latinWords == 1 && latinLetters >= 6 && latinDigits == 0 && !latinAllUpper)
	if !validLatin {
		return "", "", false
	}

	left := trimTitlePunct(s[:words[splitIdx-1].end])
	right := trimTitlePunct(s[words[splitIdx].start:])
	if left == "" || right == "" ||
		strings.Count(left, "「") != strings.Count(left, "」") ||
		strings.Count(left, "『") != strings.Count(left, "』") {
		return "", "", false
	}
	return left, right, true
}

func analyzeWordSpan(s string, st, end int) wordSpan {
	w := wordSpan{start: st, end: end, allUpper: true}
	var han, kana int
	for i := st; i < end; {
		if s[i] < utf8.RuneSelf {
			if isASCIILetter(s[i]) {
				w.letters++
				if s[i] >= 'a' && s[i] <= 'z' {
					w.allUpper = false
				}
			} else if isASCIIDigit(s[i]) {
				w.digits++
			}
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		if isKana(r) {
			kana++
		} else if isHan(r) {
			han++
		}
		i += sz
	}
	w.cjkCnt = han + kana
	switch {
	case w.cjkCnt > 0 && (w.letters == 0 || (w.cjkCnt >= 2 && w.cjkCnt > w.letters)):
		w.script = scriptCJK
	case w.letters > 0 && w.cjkCnt == 0:
		w.script = scriptLatin
	default:
		w.script = scriptNeutral
	}
	return w
}

func assignTitleByLang(meta *Metadata, seg string) {
	if seg = trimTitlePunct(seg); seg == "" {
		return
	}
	switch classifySegmentLanguage(seg) {
	case scriptJP:
		if meta.TitleJP == "" {
			meta.TitleJP = seg
		}
	case scriptCJK:
		if meta.TitleZH == "" {
			meta.TitleZH = seg
		}
	case scriptLatin:
		if meta.TitleEN == "" {
			meta.TitleEN = seg
		}
	}
}

func splitAliasBlock(raw string) []string {
	var out []string
	start := 0
	for i := 0; i < len(raw); {
		if raw[i] == '|' || raw[i] == '/' {
			if seg := trimTitlePunct(raw[start:i]); seg != "" {
				out = append(out, seg)
			}
			i++
			start = i
			continue
		}
		if raw[i] >= utf8.RuneSelf {
			r, sz := utf8.DecodeRuneInString(raw[i:])
			if r == '／' {
				if seg := trimTitlePunct(raw[start:i]); seg != "" {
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
	if seg := trimTitlePunct(raw[start:]); seg != "" {
		out = append(out, seg)
	}
	return out
}

// applyOverrides 应用 TOML 中的 [[patch.override]] 字段覆盖补丁
func (p *Parser) applyOverrides(raw string, meta *Metadata) {
	for _, ov := range p.rules.overrides {
		if len(ov.When) == 0 {
			continue
		}
		matched := true
		for _, sub := range ov.When {
			if !strings.Contains(raw, sub) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		if ov.TitleZH != "" {
			meta.TitleZH = ov.TitleZH
		}
		if ov.TitleJP != "" {
			meta.TitleJP = ov.TitleJP
		}
		if ov.TitleEN != "" {
			meta.TitleEN = ov.TitleEN
		}
		if ov.Title != "" {
			meta.Title = ov.Title
		} else if ov.TitleZH != "" {
			meta.Title = ov.TitleZH
		}
		if ov.Group != "" {
			meta.Groups = []string{ov.Group}
		}
		if ov.Season > 0 {
			meta.Season = ov.Season
		}
		if ov.Episode > 0 {
			meta.Episode = ov.Episode
			meta.Collection = false
		}
	}
}
