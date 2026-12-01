package anititleparser

import "strings"

var chineseNumbers = map[string]int{
	"一": 1, "二": 2, "三": 3, "四": 4, "五": 5,
	"六": 6, "七": 7, "八": 8, "九": 9, "十": 10,
}

var romanNumbers = map[string]int{
	"II": 2, "III": 3, "IV": 4, "V": 5,
	"Ⅱ": 2, "Ⅲ": 3, "Ⅳ": 4, "Ⅴ": 5,
}

var englishOrdinalSeasons = map[string]int{
	"first": 1, "second": 2, "third": 3, "fourth": 4, "fifth": 5,
}

// parseSeasonEpisodeCombined 解析 S01E12 / S1EP05 / S02E12.5 / S01E04v2
func parseSeasonEpisodeCombined(s string) (season int, ep int, epRaw string, point5 bool, ver int, ok bool) {
	if len(s) < 4 || (s[0] != 'S' && s[0] != 's') {
		return
	}
	i := 1
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
	}
	if i == 1 || i > 3 || i >= len(s) {
		return
	}
	sNum, okS := parseUint(s[1:i])
	if !okS || sNum == 0 || sNum > 30 || (s[i] != 'E' && s[i] != 'e') {
		return
	}
	i++
	if i < len(s) && (s[i] == 'P' || s[i] == 'p') {
		i++
	}
	eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s[i:])
	if !okE {
		return
	}
	return sNum, eNum, eRaw, p5, v, true
}

// parseNumericEpSuffix 解析集数主体及可选 .5 / v2 后缀
func parseNumericEpSuffix(s string) (ep int, epRaw string, point5 bool, ver int, ok bool) {
	i := 0
	for i < len(s) && isASCIIDigit(s[i]) {
		i++
	}
	if i == 0 || i > 4 {
		return
	}
	n, okN := parseUint(s[:i])
	if !okN || n > 2000 {
		return
	}
	rem, rawEnd := s[i:], i
	if strings.HasPrefix(rem, ".5") {
		point5 = true
		rem = rem[2:]
		rawEnd += 2
	}
	if len(rem) >= 2 && (rem[0] == 'v' || rem[0] == 'V') {
		v, okV := parseUint(rem[1:])
		if !okV || v == 0 || v > 9 {
			return
		}
		ver = v
		rawEnd = len(s)
		rem = ""
	}
	if len(rem) != 0 {
		return
	}
	return n, s[:rawEnd], point5, ver, true
}

// parseCollectionToken 解析合集：全110话 / 第01-02話 / 01-12 / 01~12 / 01-13END / vol.1-2 / S01-S04
func parseCollectionToken(s string) (isCol bool, start int, end int, tag string, ok bool) {
	if strings.HasPrefix(s, "全") {
		if body, hasUnit := trimEpisodeUnitSuffix(s[len("全"):]); hasUnit {
			if body == "" {
				return true, 0, 0, "", true
			}
			if n, okN := parseUint(body); okN && n > 0 {
				return true, 1, n, "", true
			}
		}
	}
	if hasPrefixFoldASCII(s, "vol.") {
		rem := s[4:]
		if st, ed, okR := parseDigitRange(rem); okR {
			return true, st, ed, "", true
		}
		if _, okN := parseUint(rem); okN {
			return true, 0, 0, "", true
		}
	}
	if len(s) >= 4 && (s[0] == 'S' || s[0] == 's') {
		for idx := 1; idx < len(s)-1; idx++ {
			if s[idx] == '-' || s[idx] == '~' {
				rhs := s[idx+1:]
				if len(rhs) > 0 && (rhs[0] == 'S' || rhs[0] == 's') {
					rhs = rhs[1:]
				}
				s1, ok1 := parseUint(s[1:idx])
				s2, ok2 := parseUint(rhs)
				if ok1 && ok2 && s1 < s2 && s2 <= 30 {
					return true, 0, 0, "", true
				}
			}
		}
	}

	work := s
	hasZh := false
	if strings.HasPrefix(work, "第") {
		work = work[len("第"):]
		hasZh = true
	}
	if body, hasUnit := trimEpisodeUnitSuffix(work); hasUnit {
		work = body
		hasZh = true
	}
	if hasSuffixFoldASCII(work, "end") {
		tag, work = "END", work[:len(work)-3]
	} else if hasSuffixFoldASCII(work, "fin") {
		tag, work = "Fin", work[:len(work)-3]
	}
	if st, ed, okR := parseDigitRange(work); okR {
		if st >= 1900 && ed >= 1900 {
			return false, 0, 0, "", false
		}
		if hasZh || st < ed {
			return true, st, ed, tag, true
		}
	}
	return false, 0, 0, "", false
}

func parseDigitRange(s string) (int, int, bool) {
	sep := -1
	for i := 1; i < len(s)-1; i++ {
		if s[i] == '-' || s[i] == '~' {
			sep = i
			break
		}
	}
	if sep < 0 {
		return 0, 0, false
	}
	a, okA := parseUint(s[:sep])
	b, okB := parseUint(s[sep+1:])
	if !okA || !okB || a >= b || b > 3000 {
		return 0, 0, false
	}
	return a, b, true
}

func trimEpisodeUnitSuffix(s string) (string, bool) {
	for _, u := range []string{"话", "話", "集"} {
		if strings.HasSuffix(s, u) {
			return s[:len(s)-len(u)], true
		}
	}
	return s, false
}

// tryParseStrongSeason 解析强季度特征（返回 season, raw, consumedTokens, ok）
func (p *Parser) tryParseStrongSeason(b *Block, ti int) (int, string, int, bool) {
	s := p.tokens[ti].Text

	// 1. 中文：第X季 / 第X期 / 第X部分 / 第X部
	if strings.HasPrefix(s, "第") {
		rem := s[len("第"):]
		for _, suf := range []string{"部分", "季", "期", "部"} {
			if strings.HasSuffix(rem, suf) {
				if n, ok := parseChineseOrArabic(rem[:len(rem)-len(suf)]); ok && n >= 1 && n <= 30 {
					return n, s, 1, true
				}
			}
		}
	}

	// 2. S02 / S3
	if (len(s) == 2 || len(s) == 3) && (s[0] == 'S' || s[0] == 's') {
		if n, ok := parseUint(s[1:]); ok && n >= 1 && n <= 30 {
			return n, s, 1, true
		}
	}

	// 3. Season2 / Season 2（要求空格或下划线分隔，防止误吞 "Season - 21"）
	if hasPrefixFoldASCII(s, "season") {
		rest := s[6:]
		if rest == "" && ti+1 < b.TokEnd {
			next := p.tokens[ti+1]
			if next.DelimPrev == ' ' || next.DelimPrev == '_' {
				if n, ok := parseUint(next.Text); ok && n >= 1 && n <= 30 {
					return n, s + " " + next.Text, 2, true
				}
			}
		} else if n, ok := parseUint(rest); ok && n >= 1 && n <= 30 {
			return n, s, 1, true
		}
	}

	// 4. Second Season / Third Season
	if ti+1 < b.TokEnd && equalFoldASCII(p.tokens[ti+1].Text, "season") &&
		(p.tokens[ti+1].DelimPrev == ' ' || p.tokens[ti+1].DelimPrev == '_') {
		var buf [16]byte
		if len(s) <= len(buf) {
			for k := 0; k < len(s); k++ {
				c := s[k]
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				buf[k] = c
			}
			if n, ok := englishOrdinalSeasons[string(buf[:len(s)])]; ok {
				return n, s + " " + p.tokens[ti+1].Text, 2, true
			}
		}
	}

	// 5. 2nd / 3rd / 4th (+ 可选 Season)
	if n, ok := parseOrdinalSeason(s); ok {
		if ti+1 < b.TokEnd && equalFoldASCII(p.tokens[ti+1].Text, "season") {
			return n, s + " " + p.tokens[ti+1].Text, 2, true
		}
		if ti == b.TokEnd-1 || p.tokens[ti+1].DelimPrev == '-' || p.tokens[ti+1].DelimPrev == '/' {
			return n, s, 1, true
		}
	}

	// 6. Part 2 / Part2
	if hasPrefixFoldASCII(s, "part") {
		rest := s[4:]
		if rest == "" && ti+1 < b.TokEnd && (p.tokens[ti+1].DelimPrev == ' ' || p.tokens[ti+1].DelimPrev == '_') {
			if n, ok := parseUint(p.tokens[ti+1].Text); ok && n >= 1 && n <= 10 {
				return n, s + " " + p.tokens[ti+1].Text, 2, true
			}
		} else if n, ok := parseUint(rest); ok && n >= 1 && n <= 10 {
			return n, s, 1, true
		}
	}

	// 7. 罗马数字 II / III / IV / V / Ⅱ / Ⅲ / Ⅳ / Ⅴ
	if n, ok := romanNumbers[s]; ok {
		if ti == b.TokEnd-1 || p.tokens[ti+1].DelimPrev == '/' || p.tokens[ti+1].DelimPrev == '-' || p.tokens[ti+1].Kind.isRightAnchor() {
			return n, s, 1, true
		}
	}

	return 0, "", 0, false
}

func parseOrdinalSeason(s string) (int, bool) {
	if len(s) < 3 || len(s) > 4 {
		return 0, false
	}
	suf := s[len(s)-2:]
	if !equalFoldASCII(suf, "nd") && !equalFoldASCII(suf, "rd") && !equalFoldASCII(suf, "th") && !equalFoldASCII(suf, "st") {
		return 0, false
	}
	n, ok := parseUint(s[:len(s)-2])
	return n, ok && n >= 1 && n <= 10
}

// parseStrongEpisode 解析强集数（第12话、02集、EP33、04v2、12END、17.5、09(57) 等）
func parseStrongEpisode(s string, enclosed bool, delimPrev byte) (ep int, epRaw string, point5 bool, ver int, tag string, ok bool) {
	if body, hasUnit := trimEpisodeUnitSuffix(s); hasUnit {
		hasPrefix := false
		if idx := strings.LastIndex(body, "第"); idx >= 0 {
			body = body[idx+len("第"):]
			hasPrefix = true
		}
		if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(body); okE {
			return eNum, eRaw, p5, v, "", true
		}
		if hasPrefix {
			if n, okC := chineseNumbers[body]; okC {
				return n, s, false, 0, "", true
			}
		}
	}

	if lp := strings.IndexByte(s, '('); lp > 0 && s[len(s)-1] == ')' {
		if isNumberOrDecimal(s[lp+1 : len(s)-1]) {
			if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s[:lp]); okE {
				return eNum, eRaw, p5, v, "", true
			}
		}
	}

	if len(s) >= 3 && hasPrefixFoldASCII(s, "ep") {
		if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s[2:]); okE {
			return eNum, eRaw, p5, v, "", true
		}
	}

	if len(s) >= 2 && (s[0] == 'E' || s[0] == 'e') && (enclosed || delimPrev != 0) {
		if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s[1:]); okE {
			return eNum, eRaw, p5, v, "", true
		}
	}

	for _, suf := range []struct {
		low string
		tag string
	}{{"end", "END"}, {"fin", "Fin"}, {"pre", ""}} {
		if len(s) > len(suf.low) && hasSuffixFoldASCII(s, suf.low) {
			if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s[:len(s)-len(suf.low)]); okE {
				return eNum, eRaw, p5, v, suf.tag, true
			}
		}
	}

	if strings.IndexAny(s, "vV") > 0 {
		if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s); okE && v > 0 {
			return eNum, eRaw, p5, v, "", true
		}
	}

	if strings.HasSuffix(s, ".5") && len(s) >= 3 && len(s) <= 6 {
		if n, okN := parseUint(s[:len(s)-2]); okN && n <= 2000 {
			return n, s, true, 0, "", true
		}
	}

	return 0, "", false, 0, "", false
}

func parseStandaloneVersion(s string) (int, bool) {
	work := s
	if strings.HasSuffix(work, "版") {
		work = work[:len(work)-len("版")]
	}
	if len(work) != 2 || (work[0] != 'v' && work[0] != 'V') {
		return 0, false
	}
	v, ok := parseUint(work[1:])
	return v, ok && v >= 1 && v <= 9
}

func parseEpisodeNumber(s string) (int, bool) {
	if len(s) == 0 || len(s) > 4 {
		return 0, false
	}
	n, ok := parseUint(s)
	if !ok || n > 2000 {
		return 0, false
	}
	if len(s) == 4 && n >= 1950 && n <= 2099 {
		return 0, false
	}
	return n, true
}
