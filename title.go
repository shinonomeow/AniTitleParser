package anititleparser

import (
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// extractTitle 从首个标题承载单元按分隔符切出多语种标题，收敛重复尾集数并用 {...} 别名块补齐缺失语种
func extractTitle(doc *document, rules *ruleset.Compiled, meta *Metadata) {
	var segs []string
	tailEp := false
	for start := 0; start < len(doc.blocks); {
		_, end := doc.unitRange(start)
		b0 := doc.blocks[start]
		if b0.Bracket == bracketBrace || !doc.rangeHasUnknown(start, end) {
			start = end
			continue
		}
		part, hitAnchor, epTail := collectSegments(doc, start, end)
		if len(part) == 0 {
			start = end
			continue
		}
		segs = append(segs, part...)
		tailEp = epTail

		// 裸文本标题被已知圆括号块（如 (2024)、(无修版)）打断时，继续收集紧随其后的裸文本标题段
		if !b0.enclosed() && !hitAnchor {
			trailing, trTailEp := collectTrailingPlainTitle(doc, end)
			segs = append(segs, trailing...)
			tailEp = tailEp || trTailEp
		}
		break
	}

	segs = stripRepeatedTrailingEpisode(segs, meta, tailEp)

	for _, seg := range segs {
		assignTitleByLang(meta, seg)
	}

	for start := 0; start < len(doc.blocks); {
		_, end := doc.unitRange(start)
		if doc.blocks[start].Bracket == bracketBrace {
			raw := doc.cleaned[doc.blocks[start].Start:doc.blocks[end-1].End]
			for _, part := range splitAliasSegments(raw, rules.Separators()) {
				assignTitleByLang(meta, part)
			}
		}
		start = end
	}

	refreshPrimaryTitle(meta, segs)
}

func collectTrailingPlainTitle(doc *document, from int) ([]string, bool) {
	var segs []string
	tailEp := false
	start := from
	for start < len(doc.blocks) {
		for start < len(doc.blocks) {
			_, end := doc.unitRange(start)
			if doc.blocks[start].Bracket == bracketParen && doc.rangeAllKnown(start, end) {
				start = end
				continue
			}
			break
		}
		if start >= len(doc.blocks) || doc.blocks[start].enclosed() {
			break
		}
		_, end := doc.unitRange(start)
		part, hitAnchor, epTail := collectSegments(doc, start, end)
		if len(part) > 0 {
			segs = append(segs, part...)
		}
		if epTail {
			tailEp = true
		}
		if hitAnchor {
			break
		}
		start = end
	}
	return segs, tailEp
}

func collectSegments(doc *document, start, end int) (segs []string, hitAnchor bool, tailEp bool) {
	segSt, segEd := -1, -1

	flush := func() {
		if segSt >= 0 {
			raw := trimTitlePunct(doc.cleaned[doc.blocks[segSt].Start:doc.blocks[segEd].End])
			if raw != "" {
				segs = append(segs, raw)
			}
		}
		segSt, segEd = -1, -1
	}

	for bi := start; bi < end; bi++ {
		b := doc.blocks[bi]
		if b.Kind.IsRightAnchor() && (b.Kind != ruleset.KindNoise || segSt >= 0 || len(segs) > 0) {
			hitAnchor = true
			tailEp = b.TailEp
			break
		}
		if b.Kind != ruleset.KindUnknown {
			flush()
			continue
		}
		if segSt >= 0 && b.DelimPrev == delimSep {
			flush()
		}
		if segSt < 0 {
			segSt = bi
		}
		segEd = bi
	}
	flush()
	return segs, hitAnchor, tailEp
}

// stripRepeatedTrailingEpisode 剥离多语分段末尾重复出现的同一集数（如 "A 09 | B 09 | C 09"）
func stripRepeatedTrailingEpisode(segs []string, meta *Metadata, tailEp bool) []string {
	if len(segs) < 2 || meta.Collection {
		return segs
	}
	if meta.Episode > 0 {
		if !tailEp {
			return segs
		}
		stripped := make([]string, len(segs))
		for i := 0; i < len(segs)-1; i++ {
			prefix, num, _, ok := trailingSegNumber(segs[i])
			if !ok || num != meta.Episode {
				return segs
			}
			stripped[i] = prefix
		}
		stripped[len(segs)-1] = segs[len(segs)-1]
		return stripped
	}

	// 未提取到集数且多语段均以同一 2+ 位数字结尾（如 "暗跃帝位争い12❘...12"）
	stripped := make([]string, len(segs))
	commonNum, commonRaw := 0, ""
	for i, seg := range segs {
		prefix, num, rawNum, ok := trailingSegNumber(seg)
		if !ok || len(rawNum) < 2 {
			return segs
		}
		if i == 0 {
			commonNum, commonRaw = num, rawNum
		} else if num != commonNum {
			return segs
		}
		stripped[i] = prefix
	}
	meta.Episode = commonNum
	meta.EpisodeRaw = commonRaw
	return stripped
}

func trailingSegNumber(seg string) (prefix string, num int, rawNum string, ok bool) {
	i := len(seg)
	for i > 0 && isASCIIDigit(seg[i-1]) {
		i--
	}
	if i == len(seg) || i == 0 {
		return "", 0, "", false
	}
	rawNum = seg[i:]
	if len(rawNum) > 4 {
		return "", 0, "", false
	}
	r, _ := utf8.DecodeLastRuneInString(seg[:i])
	if r != ' ' && r != '\t' && r != '　' && r < 0x3040 {
		return "", 0, "", false
	}
	n, valid := parseEpisodeNumber(rawNum)
	if !valid {
		return "", 0, "", false
	}
	prefix = trimTitlePunct(seg[:i])
	if prefix == "" {
		return "", 0, "", false
	}
	return prefix, n, rawNum, true
}

func assignTitleByLang(meta *Metadata, seg string) {
	if seg = trimTitlePunct(seg); seg == "" {
		return
	}
	switch classifyLanguage(seg) {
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

func refreshPrimaryTitle(meta *Metadata, fallback []string) {
	switch {
	case meta.TitleZH != "":
		meta.Title = meta.TitleZH
	case meta.TitleJP != "":
		meta.Title = meta.TitleJP
	case meta.TitleEN != "":
		meta.Title = meta.TitleEN
	case len(fallback) > 0:
		meta.Title = fallback[0]
	default:
		meta.Title = ""
	}
}

func splitAliasSegments(raw string, separators []string) []string {
	parts := []string{raw}
	for _, sep := range separators {
		var next []string
		for _, p := range parts {
			next = append(next, strings.Split(p, sep)...)
		}
		parts = next
	}
	var out []string
	for _, p := range parts {
		if p = trimTitlePunct(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
