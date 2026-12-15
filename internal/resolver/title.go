package resolver

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// ExtractTitle 取第一个承载标题的块，按硬分隔符切段并按文字脚本分配到 zh / jp / en，
// 再用 {...} 别名块补齐缺失语种。
func ExtractTitle(doc *lexer.Document, rules *ruleset.Compiled, res *Result) {
	var segs []string
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if skipRole(b.Role) || b.Role == lexer.RoleEpisode || !doc.BlockHasUnknown(bi) {
			continue
		}
		segs = collectSegments(doc, bi)
		b.Role = lexer.RoleTitle
		break
	}
	for _, seg := range segs {
		assignTitleByLang(res, seg)
	}

	for bi := range doc.Blocks {
		if doc.Blocks[bi].Role != lexer.RoleAlias {
			continue
		}
		for _, part := range splitBySeparators(doc.Blocks[bi].Raw, rules.Separators()) {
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
		res.Title = segs[0]
	}
}

// collectSegments 收集块内主锚点之前的未知词元，遇到已知词元或硬分隔符时切段
func collectSegments(doc *lexer.Document, bi int) []string {
	b := &doc.Blocks[bi]
	var segs []string
	start, end := -1, -1
	flush := func() {
		if start >= 0 {
			raw := doc.Cleaned[doc.Tokens[start].Start:doc.Tokens[end].End]
			if b.DotMode {
				raw = strings.ReplaceAll(raw, ".", " ")
			}
			if raw = lexer.TrimTitlePunct(raw); raw != "" {
				segs = append(segs, raw)
			}
		}
		start, end = -1, -1
	}

	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		tok := doc.Tokens[ti]
		if tok.Kind.IsRightAnchor() && (tok.Kind != ruleset.KindNoise || start >= 0 || len(segs) > 0) {
			break
		}
		if tok.Kind != ruleset.KindUnknown {
			flush()
			continue
		}
		if start >= 0 && isSegmentBreak(tok) {
			flush()
		}
		if start < 0 {
			start = ti
		}
		end = ti
	}
	flush()
	return segs
}

func isSegmentBreak(cur lexer.Token) bool {
	switch cur.DelimPrev {
	case lexer.DelimSep, lexer.DelimTilde:
		return true
	}
	return cur.MultiSpace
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

// splitBySeparators 按分隔符把别名块切成多段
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
		if p = lexer.TrimTitlePunct(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
