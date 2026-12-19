package anititleparser

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// extractTitle 从首个标题承载块按分隔符切出多语种标题，并用 {...} 别名块补齐缺失语种
func extractTitle(doc *document, rules *ruleset.Compiled, meta *Metadata) {
	var segs []string
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if skipBlockRole(b.role) || b.role == roleEpisode || !doc.blockHasUnknown(bi) {
			continue
		}
		part, hitAnchor := collectSegments(doc, bi)
		if len(part) == 0 {
			continue
		}
		segs = append(segs, part...)
		b.role = roleTitle

		// 裸文本标题被已知圆括号块（如 (2024)、(无修版)）打断时，继续收集紧随其后的裸文本标题段
		if !b.enclosed() && !hitAnchor {
			segs = append(segs, collectTrailingPlainTitle(doc, bi+1)...)
		}
		break
	}

	for _, seg := range segs {
		assignTitleByLang(meta, seg)
	}

	for bi := range doc.blocks {
		if doc.blocks[bi].role != roleAlias {
			continue
		}
		for _, part := range splitBySeparators(doc.blocks[bi].raw, rules.Separators()) {
			assignTitleByLang(meta, part)
		}
	}

	refreshPrimaryTitle(meta, segs)
}

func collectTrailingPlainTitle(doc *document, from int) []string {
	var segs []string
	bi := from
	for bi < len(doc.blocks) {
		for bi < len(doc.blocks) && doc.blocks[bi].bracket == bracketParen && doc.blockAllKnown(bi) {
			bi++
		}
		if bi >= len(doc.blocks) || doc.blocks[bi].enclosed() {
			break
		}
		part, hitAnchor := collectSegments(doc, bi)
		if len(part) > 0 {
			doc.blocks[bi].role = roleTitle
			segs = append(segs, part...)
		}
		if hitAnchor {
			break
		}
		bi++
	}
	return segs
}

func collectSegments(doc *document, bi int) ([]string, bool) {
	b := &doc.blocks[bi]
	var segs []string
	start, end := -1, -1
	hitAnchor := false

	flush := func() {
		if start >= 0 {
			raw := trimTitlePunct(doc.cleaned[doc.tokens[start].start:doc.tokens[end].end])
			if raw != "" {
				segs = append(segs, raw)
			}
		}
		start, end = -1, -1
	}

	for ti := b.tokStart; ti < b.tokEnd; ti++ {
		tok := doc.tokens[ti]
		if tok.kind.IsRightAnchor() && (tok.kind != ruleset.KindNoise || start >= 0 || len(segs) > 0) {
			hitAnchor = true
			break
		}
		if tok.kind != ruleset.KindUnknown {
			flush()
			continue
		}
		if start >= 0 && tok.delimPrev == delimSep {
			flush()
		}
		if start < 0 {
			start = ti
		}
		end = ti
	}
	flush()
	return segs, hitAnchor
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

func splitBySeparators(raw string, separators []string) []string {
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
