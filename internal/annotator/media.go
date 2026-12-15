package annotator

import (
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// MediaAnnotator 负责词表查找（整词、整块）与日期/年份识别。
// 复合词（HEVC-10bit / 简繁内封字幕）已在词法阶段二次拆分为独立词元。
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
			}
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

// ParseYear 解析 4 位合法年份（1950..2099）
func ParseYear(s string) (int, bool) {
	if len(s) != 4 {
		return 0, false
	}
	y, ok := lexer.ParseUint(s)
	return y, ok && y >= 1950 && y <= 2099
}
