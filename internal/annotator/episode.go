package annotator

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

var chineseDigits = map[string]int{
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

// EpisodeAnnotator 负责强季/集/合集/半集/版本状态机标注
type EpisodeAnnotator struct{}

func (EpisodeAnnotator) Annotate(doc *lexer.Document, _ *ruleset.Compiled, bag *CandidateBag) {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleNoise || b.Role == lexer.RoleGroup || b.Role == lexer.RoleAlias {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &doc.Tokens[ti]
			if tok.Kind != ruleset.KindUnknown || tok.Protected {
				continue
			}

			// 1. S01E12 / S1EP05 / S02E12.5 / S01E04v2
			if sNum, eNum, eRaw, p5, ver, ok := parseSeasonEpisodeCombined(tok.Text); ok {
				doc.SetToken(ti, ruleset.KindEpisode, lexer.ConfExplicit, "sxe")
				bag.Seasons = append(bag.Seasons, SeasonCandidate{
					Value: sNum, Raw: tok.Text, TokStart: ti, TokEnd: ti + 1,
					Conf: lexer.ConfStrong, Reason: "sxe",
				})
				bag.Episodes = append(bag.Episodes, EpisodeCandidate{
					Value: eNum, Raw: eRaw, Point5: p5, Version: ver,
					TokIdx: ti, BlockIdx: bi, Conf: lexer.ConfExplicit, Reason: "sxe",
				})
				continue
			}

			// 2. 合集：全110话 / 第01-02話 / 01-12 / 01~12 / 01-13END / vol.1-2 / S01-S04
			if st, ed, tag, ok := parseCollectionToken(tok.Text); ok {
				doc.SetToken(ti, ruleset.KindCollection, lexer.ConfStrong, "collection")
				bag.Collections = append(bag.Collections, CollectionCandidate{
					Start: st, End: ed, Tag: tag, TokIdx: ti,
					Conf: lexer.ConfStrong, Reason: "collection",
				})
				continue
			}

			// 3. 强季度：第X季 / S02 / Season 2 / Second Season / 2nd Season / Part 2 / 罗马数字
			if sNum, sRaw, consumed, ok := tryParseStrongSeason(doc, b, ti); ok {
				for k := 0; k < consumed; k++ {
					doc.SetToken(ti+k, ruleset.KindSeason, lexer.ConfStrong, "strong_season")
				}
				bag.Seasons = append(bag.Seasons, SeasonCandidate{
					Value: sNum, Raw: sRaw, TokStart: ti, TokEnd: ti + consumed,
					Conf: lexer.ConfStrong, Reason: "strong_season",
				})
				ti += consumed - 1
				continue
			}

			// 4. 强集数：第12话 / 02集 / EP33 / E05 / 04v2 / 12END / 17.5 / 09(57)
			if eNum, eRaw, p5, ver, tag, ok := parseStrongEpisode(tok.Text, b.Enclosed(), tok.DelimPrev); ok {
				doc.SetToken(ti, ruleset.KindEpisode, lexer.ConfStrong, "strong_episode")
				bag.Episodes = append(bag.Episodes, EpisodeCandidate{
					Value: eNum, Raw: eRaw, Point5: p5, Version: ver, Tag: tag,
					TokIdx: ti, BlockIdx: bi, Conf: lexer.ConfStrong, Reason: "strong_episode",
				})
				continue
			}

			// 5. 独立版本号：v2 / V3 / v2版
			if ver, ok := parseStandaloneVersion(tok.Text); ok && (b.Enclosed() || tok.DelimPrev != lexer.DelimNone) {
				doc.SetToken(ti, ruleset.KindVersion, lexer.ConfStrong, "standalone_version")
				bag.Versions = append(bag.Versions, VersionCandidate{
					Value: ver, TokIdx: ti, Conf: lexer.ConfStrong, Reason: "standalone_version",
				})
			}
		}
	}
}

// ParseChineseOrArabic 将中文数字（一~九十九）或阿拉伯数字转为整数
func ParseChineseOrArabic(s string) (int, bool) {
	if n, ok := lexer.ParseUint(s); ok {
		return n, true
	}
	if v, ok := chineseDigits[s]; ok {
		return v, true
	}
	// 支持 十一~九十九
	idx := strings.Index(s, "十")
	if idx < 0 {
		return 0, false
	}
	tens := 1
	if idx > 0 {
		v, ok := chineseDigits[s[:idx]]
		if !ok || v >= 10 {
			return 0, false
		}
		tens = v
	}
	ones := 0
	rem := s[idx+len("十"):]
	if rem != "" {
		v, ok := chineseDigits[rem]
		if !ok || v >= 10 {
			return 0, false
		}
		ones = v
	}
	return tens*10 + ones, true
}

// ParseEpisodeNumber 解析纯数字集数（排除 4 位年份）
func ParseEpisodeNumber(s string) (int, bool) {
	if len(s) == 0 || len(s) > 4 {
		return 0, false
	}
	n, ok := lexer.ParseUint(s)
	if !ok || n > 2000 {
		return 0, false
	}
	if len(s) == 4 && n >= 1950 && n <= 2099 {
		return 0, false
	}
	return n, true
}

func parseSeasonEpisodeCombined(s string) (season int, ep int, epRaw string, point5 bool, ver int, ok bool) {
	if len(s) < 4 || (s[0] != 'S' && s[0] != 's') {
		return
	}
	i := 1
	for i < len(s) && lexer.IsASCIIDigit(s[i]) {
		i++
	}
	if i == 1 || i > 3 || i >= len(s) {
		return
	}
	sNum, okS := lexer.ParseUint(s[1:i])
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

func parseNumericEpSuffix(s string) (ep int, epRaw string, point5 bool, ver int, ok bool) {
	i := 0
	for i < len(s) && lexer.IsASCIIDigit(s[i]) {
		i++
	}
	if i == 0 || i > 4 {
		return
	}
	n, okN := lexer.ParseUint(s[:i])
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
		v, okV := lexer.ParseUint(rem[1:])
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

func parseCollectionToken(s string) (start int, end int, tag string, ok bool) {
	if strings.HasPrefix(s, "全") {
		if body, hasUnit := trimEpisodeUnitSuffix(s[len("全"):]); hasUnit {
			if body == "" {
				return 0, 0, "", true
			}
			if n, okN := lexer.ParseUint(body); okN && n > 0 {
				return 1, n, "", true
			}
		}
	}
	if lexer.HasPrefixFoldASCII(s, "vol.") {
		rem := s[4:]
		if st, ed, okR := parseDigitRange(rem); okR {
			return st, ed, "", true
		}
		if _, okN := lexer.ParseUint(rem); okN {
			return 0, 0, "", true
		}
	}
	if len(s) >= 4 && (s[0] == 'S' || s[0] == 's') {
		for idx := 1; idx < len(s)-1; idx++ {
			if s[idx] == '-' || s[idx] == '~' {
				rhs := s[idx+1:]
				if len(rhs) > 0 && (rhs[0] == 'S' || rhs[0] == 's') {
					rhs = rhs[1:]
				}
				s1, ok1 := lexer.ParseUint(s[1:idx])
				s2, ok2 := lexer.ParseUint(rhs)
				if ok1 && ok2 && s1 < s2 && s2 <= 30 {
					return 0, 0, "", true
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
	if lexer.HasSuffixFoldASCII(work, "end") {
		tag, work = "END", work[:len(work)-3]
	} else if lexer.HasSuffixFoldASCII(work, "fin") {
		tag, work = "Fin", work[:len(work)-3]
	}
	if st, ed, okR := parseDigitRange(work); okR {
		if st >= 1900 && ed >= 1900 {
			return 0, 0, "", false
		}
		if hasZh || st < ed {
			return st, ed, tag, true
		}
	}
	return 0, 0, "", false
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
	a, okA := lexer.ParseUint(s[:sep])
	b, okB := lexer.ParseUint(s[sep+1:])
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

func tryParseStrongSeason(doc *lexer.Document, b *lexer.Block, ti int) (int, string, int, bool) {
	s := doc.Tokens[ti].Text

	// 1. 中文：第X季 / 第X期 / 第X部分 / 第X部
	if strings.HasPrefix(s, "第") {
		rem := s[len("第"):]
		for _, suf := range []string{"部分", "季", "期", "部"} {
			if strings.HasSuffix(rem, suf) {
				if n, ok := ParseChineseOrArabic(rem[:len(rem)-len(suf)]); ok && n >= 1 && n <= 30 {
					return n, s, 1, true
				}
			}
		}
	}

	// 2. S02 / S3
	if (len(s) == 2 || len(s) == 3) && (s[0] == 'S' || s[0] == 's') {
		if n, ok := lexer.ParseUint(s[1:]); ok && n >= 1 && n <= 30 {
			return n, s, 1, true
		}
	}

	// 3. Season2 / Season 2（要求空格或下划线分隔，防止误吞 "Season - 21"）
	if lexer.HasPrefixFoldASCII(s, "season") {
		rest := s[6:]
		if rest == "" && ti+1 < b.TokEnd {
			next := doc.Tokens[ti+1]
			if next.DelimPrev == lexer.DelimSpace || next.DelimPrev == lexer.DelimUnder {
				if n, ok := lexer.ParseUint(next.Text); ok && n >= 1 && n <= 30 {
					return n, s + " " + next.Text, 2, true
				}
			}
		} else if n, ok := lexer.ParseUint(rest); ok && n >= 1 && n <= 30 {
			return n, s, 1, true
		}
	}

	// 4. Second Season / Third Season
	if ti+1 < b.TokEnd && lexer.EqualFoldASCII(doc.Tokens[ti+1].Text, "season") &&
		(doc.Tokens[ti+1].DelimPrev == lexer.DelimSpace || doc.Tokens[ti+1].DelimPrev == lexer.DelimUnder) {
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
				return n, s + " " + doc.Tokens[ti+1].Text, 2, true
			}
		}
	}

	// 5. 2nd / 3rd / 4th (+ 可选 Season)
	if n, ok := parseOrdinalSeason(s); ok {
		if ti+1 < b.TokEnd && lexer.EqualFoldASCII(doc.Tokens[ti+1].Text, "season") {
			return n, s + " " + doc.Tokens[ti+1].Text, 2, true
		}
		if ti == b.TokEnd-1 || doc.Tokens[ti+1].DelimPrev == lexer.DelimDash || doc.Tokens[ti+1].DelimPrev == lexer.DelimSlash {
			return n, s, 1, true
		}
	}

	// 6. Part 2 / Part2
	if lexer.HasPrefixFoldASCII(s, "part") {
		rest := s[4:]
		if rest == "" && ti+1 < b.TokEnd && (doc.Tokens[ti+1].DelimPrev == lexer.DelimSpace || doc.Tokens[ti+1].DelimPrev == lexer.DelimUnder) {
			if n, ok := lexer.ParseUint(doc.Tokens[ti+1].Text); ok && n >= 1 && n <= 10 {
				return n, s + " " + doc.Tokens[ti+1].Text, 2, true
			}
		} else if n, ok := lexer.ParseUint(rest); ok && n >= 1 && n <= 10 {
			return n, s, 1, true
		}
	}

	// 7. 罗马数字 II / III / IV / V / Ⅱ / Ⅲ / Ⅳ / Ⅴ
	if n, ok := romanNumbers[s]; ok {
		if ti == b.TokEnd-1 || doc.Tokens[ti+1].DelimPrev == lexer.DelimSlash ||
			doc.Tokens[ti+1].DelimPrev == lexer.DelimDash || doc.Tokens[ti+1].Kind.IsRightAnchor() {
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
	if !lexer.EqualFoldASCII(suf, "nd") && !lexer.EqualFoldASCII(suf, "rd") &&
		!lexer.EqualFoldASCII(suf, "th") && !lexer.EqualFoldASCII(suf, "st") {
		return 0, false
	}
	n, ok := lexer.ParseUint(s[:len(s)-2])
	return n, ok && n >= 1 && n <= 10
}

func parseStrongEpisode(s string, enclosed bool, delimPrev lexer.DelimKind) (ep int, epRaw string, point5 bool, ver int, tag string, ok bool) {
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
			if n, okC := ParseChineseOrArabic(body); okC {
				return n, s, false, 0, "", true
			}
		}
	}

	if lp := strings.IndexByte(s, '('); lp > 0 && s[len(s)-1] == ')' {
		if IsNumberOrDecimal(s[lp+1 : len(s)-1]) {
			if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s[:lp]); okE {
				return eNum, eRaw, p5, v, "", true
			}
		}
	}

	if len(s) >= 3 && lexer.HasPrefixFoldASCII(s, "ep") {
		if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s[2:]); okE {
			return eNum, eRaw, p5, v, "", true
		}
	}

	if len(s) >= 2 && (s[0] == 'E' || s[0] == 'e') && (enclosed || delimPrev != lexer.DelimNone) {
		if eNum, eRaw, p5, v, okE := parseNumericEpSuffix(s[1:]); okE {
			return eNum, eRaw, p5, v, "", true
		}
	}

	for _, suf := range []struct {
		low string
		tag string
	}{{"end", "END"}, {"fin", "Fin"}, {"pre", ""}} {
		if len(s) > len(suf.low) && lexer.HasSuffixFoldASCII(s, suf.low) {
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
		if n, okN := lexer.ParseUint(s[:len(s)-2]); okN && n <= 2000 {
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
	v, ok := lexer.ParseUint(work[1:])
	return v, ok && v >= 1 && v <= 9
}
