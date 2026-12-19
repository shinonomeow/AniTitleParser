package anititleparser

import "github.com/shinonomeow/AniTitleParser/internal/ruleset"

// extractTitle 从首个标题承载单元按分隔符切出多语种标题
func extractTitle(doc *document, rules *ruleset.Compiled, meta *Metadata) {
	seps := rules.Separators()
	var segs []string
	for start := 0; start < len(doc.blocks); {
		_, end := doc.unitRange(start)
		if !doc.rangeHasUnknown(start, end) {
			start = end
			continue
		}
		segs = collectSegments(doc, start, end, seps)
		if len(segs) > 0 {
			break
		}
		start = end
	}

	for _, seg := range segs {
		assignTitleByLang(meta, seg, seps)
	}
	refreshPrimaryTitle(meta, segs)
}

func collectSegments(doc *document, start, end int, seps []string) []string {
	var segs []string
	segSt, segEd := -1, -1

	flush := func() {
		if segSt >= 0 {
			raw := trimTitlePunct(doc.cleaned[doc.blocks[segSt].Start:doc.blocks[segEd].End], seps)
			if raw != "" {
				segs = append(segs, raw)
			}
		}
		segSt, segEd = -1, -1
	}

	for bi := start; bi < end; bi++ {
		b := doc.blocks[bi]
		if b.Kind.IsRightAnchor() && (b.Kind != ruleset.KindNoise || segSt >= 0 || len(segs) > 0) {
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
	return segs
}

func assignTitleByLang(meta *Metadata, seg string, seps []string) {
	if seg = trimTitlePunct(seg, seps); seg == "" {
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
