package annotator

import (
	"strings"
	"unicode/utf8"

	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// MediaAnnotator 负责词表查找：整词、整块、连字符复合词（HEVC-10bit）与无分隔连写（简繁内封），
// 以及日期/年份这类与规则无关的通用结构。
type MediaAnnotator struct{}

func (MediaAnnotator) Annotate(doc *lexer.Document, rules *ruleset.Compiled, bag *CandidateBag) {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleAlias || b.Role == lexer.RoleNoise || b.Role == lexer.RoleGroup {
			continue
		}
		if b.Enclosed() && annotateWholeBlock(doc, bi, rules, bag) {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &doc.Tokens[ti]
			if tok.Kind != ruleset.KindUnknown {
				continue
			}
			txt := tok.Text
			if b.Enclosed() {
				// 括号内技术列表常见逗号分隔（如 [1080P AVC, AAC]）
				if txt = strings.TrimRight(txt, ",;"); txt == "" {
					continue
				}
			}

			if entry, ok := rules.LookupDict(txt); ok {
				if !entry.StrictContext || b.Enclosed() {
					doc.SetToken(ti, entry.Kind, lexer.ConfStrong, "dict")
					bag.AddDictValues(ti, bi, entry, lexer.ConfStrong, "dict")
				} else {
					// scope = "tagged" 的词在括号外先挂起，由消歧阶段在主锚点之后激活
					bag.Contextual = append(bag.Contextual, ContextualEntry{TokIdx: ti, BlockIdx: bi, Entry: entry})
				}
				continue
			}
			if y, ok := lexer.IsReleaseDateFormat(txt); ok {
				doc.SetToken(ti, ruleset.KindDate, lexer.ConfStrong, "date")
				bag.Media = append(bag.Media, MediaCandidate{Kind: ruleset.KindDate, Value: txt, Year: y, TokIdx: ti, BlockIdx: bi, Conf: lexer.ConfStrong, Reason: "date"})
				continue
			}
			if strings.IndexByte(txt, '-') > 0 && tryHyphenCompound(doc, ti, bi, txt, rules, bag) {
				continue
			}
			tryGlued(doc, ti, bi, b.Enclosed(), rules, bag)
		}
	}
}

// annotateWholeBlock 整块命中：多词标签（[Multiple Subtitle]）、单独的年份块（[2024]）
func annotateWholeBlock(doc *lexer.Document, bi int, rules *ruleset.Compiled, bag *CandidateBag) bool {
	b := &doc.Blocks[bi]
	if b.TokenCount() > 1 {
		if e, ok := rules.LookupDict(b.Raw); ok && e.Kind == ruleset.KindTag {
			doc.MarkBlock(bi, lexer.RoleTech, ruleset.KindTag, lexer.ConfStrong, "block_tag")
			bag.AddDictValues(b.TokStart, bi, e, lexer.ConfStrong, "block_tag")
			return true
		}
		return false
	}
	if b.TokenCount() == 1 {
		if y, ok := ParseYear(doc.Tokens[b.TokStart].Text); ok {
			doc.MarkBlock(bi, lexer.RoleTech, ruleset.KindYear, lexer.ConfStrong, "block_year")
			bag.Media = append(bag.Media, MediaCandidate{Kind: ruleset.KindYear, Year: y, TokIdx: b.TokStart, BlockIdx: bi, Conf: lexer.ConfStrong, Reason: "block_year"})
			return true
		}
	}
	return false
}

// tryHyphenCompound 把 "HEVC-10bit-AAC" 按 '-' 拆开，每一段（或相邻几段连起来，如 WEB-DL）都必须是词表里的词
func tryHyphenCompound(doc *lexer.Document, ti, bi int, s string, rules *ruleset.Compiled, bag *CandidateBag) bool {
	var entries []ruleset.DictEntry
	parts := strings.Split(s, "-")
	for len(parts) > 0 {
		// 从最长的组合开始尝试：WEB-DL-1080p 先试 "WEB-DL-1080p"，再试 "WEB-DL"，最后 "WEB"
		matched := false
		for n := len(parts); n > 0; n-- {
			if e, ok := rules.LookupDict(strings.Join(parts[:n], "-")); ok {
				entries = append(entries, e)
				parts = parts[n:]
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	doc.SetToken(ti, entries[0].Kind, lexer.ConfStrong, "hyphen_compound")
	for _, e := range entries {
		bag.AddDictValues(ti, bi, e, lexer.ConfStrong, "hyphen_compound")
	}
	return true
}

// tryGlued 把无分隔的连写（简繁内封字幕 / TVB粤语）从左到右切成 glued 词条，必须整词切完才算命中
func tryGlued(doc *lexer.Document, ti, bi int, enclosed bool, rules *ruleset.Compiled, bag *CandidateBag) bool {
	text := doc.Tokens[ti].Text
	if isASCIIOnly(text) || (!enclosed && utf8.RuneCountInString(text) == 1) {
		return false
	}

	var matched []ruleset.CompoundPiece
	rest := strings.ToLower(text)
	for rest != "" {
		piece, ok := gluedPrefix(rest, rules.CompoundPieces(), enclosed)
		if !ok {
			return false
		}
		matched = append(matched, piece)
		rest = rest[len(piece.Text):]
	}

	// 至少要有一个有意义的切片（不能全是"字幕""语"这类填充字）；字幕语言优先作为主类型
	primary := ruleset.KindUnknown
	for _, p := range matched {
		if p.Kind != ruleset.KindNoise && (primary == ruleset.KindUnknown || p.Kind == ruleset.KindSubLang) {
			primary = p.Kind
		}
	}
	if primary == ruleset.KindUnknown {
		return false
	}

	doc.SetToken(ti, primary, lexer.ConfStrong, "glued")
	for _, p := range matched {
		if p.Kind != ruleset.KindNoise && p.Norm != "" {
			bag.Media = append(bag.Media, MediaCandidate{Kind: p.Kind, Value: p.Norm, TokIdx: ti, BlockIdx: bi, Conf: lexer.ConfStrong, Reason: "glued"})
		}
	}
	return true
}

// gluedPrefix 找出 s 开头的切片（表已按长度降序）。括号外不允许 source/tags 参与，避免误伤标题
func gluedPrefix(s string, pieces []ruleset.CompoundPiece, enclosed bool) (ruleset.CompoundPiece, bool) {
	for _, p := range pieces {
		if !enclosed && (p.Kind == ruleset.KindSource || p.Kind == ruleset.KindTag) {
			continue
		}
		if strings.HasPrefix(s, p.Text) {
			return p, true
		}
	}
	return ruleset.CompoundPiece{}, false
}

// ParseYear 解析 4 位合法年份（1950..2099）
func ParseYear(s string) (int, bool) {
	if len(s) != 4 {
		return 0, false
	}
	y, ok := lexer.ParseUint(s)
	return y, ok && y >= 1950 && y <= 2099
}

func isASCIIOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
