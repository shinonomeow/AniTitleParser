package resolver

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/annotator"
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// Disambiguate 主锚点定位、tagged 词激活、弱集数推断与字幕组位置兜底，返回主锚点词元索引（无则 -1）
func Disambiguate(doc *lexer.Document, bag *annotator.CandidateBag) int {
	anchor := findPrimaryAnchor(doc)

	// 1. 激活主锚点之后的 tagged 词
	if anchor >= 0 {
		for _, ctx := range bag.Contextual {
			if ctx.TokIdx <= anchor || skipRole(doc.Blocks[ctx.BlockIdx].Role) || doc.Tokens[ctx.TokIdx].Kind != ruleset.KindUnknown {
				continue
			}
			doc.SetToken(ctx.TokIdx, ctx.Entry.Kind, lexer.ConfContextual, "post_anchor_tagged")
			bag.AddDictValues(ctx.TokIdx, ctx.BlockIdx, ctx.Entry, lexer.ConfContextual, "post_anchor_tagged")
		}
	}

	// 2. 没有任何形状命中时，推断无标记的弱集数
	if len(bag.Collections) == 0 && len(bag.Episodes) == 0 {
		if ti := findWeakEpisode(doc, bag); ti >= 0 && (anchor < 0 || ti < anchor) {
			anchor = ti
		}
	}

	// 3. 未识别出字幕组时，用开头方括号兜底
	if len(bag.Groups) == 0 && len(doc.Blocks) >= 2 {
		fallbackLeadingGroup(doc, bag)
	}
	return anchor
}

func skipRole(r lexer.BlockRole) bool {
	return r == lexer.RoleAlias || r == lexer.RoleNoise || r == lexer.RoleGroup
}

func findPrimaryAnchor(doc *lexer.Document) int {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if skipRole(b.Role) {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			if doc.Tokens[ti].Kind.IsRightAnchor() {
				return ti
			}
		}
	}
	return -1
}

// findWeakEpisode 依次尝试："标题 - 01"、独立的 [01]、裸文本末尾的数字
func findWeakEpisode(doc *lexer.Document, bag *annotator.CandidateBag) int {
	emit := func(ti, bi, n, prio int, reason string) int {
		doc.SetToken(ti, ruleset.KindEpisode, lexer.ConfWeak, reason)
		bag.Episodes = append(bag.Episodes, annotator.EpisodeCandidate{
			Value: n, Raw: doc.Tokens[ti].Text, TokIdx: ti, BlockIdx: bi,
			Priority: prio, Conf: lexer.ConfWeak, Reason: reason,
		})
		return ti
	}

	// 1. 裸文本中 '-' 引导、且位于块尾或技术词之前的数字
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Enclosed() || b.Role != lexer.RoleUnknown {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &doc.Tokens[ti]
			if tok.Kind != ruleset.KindUnknown || tok.DelimPrev != lexer.DelimDash {
				continue
			}
			if ti == b.TokEnd-1 || doc.Tokens[ti+1].Kind.IsRightAnchor() {
				if n, ok := annotator.ParseEpisodeNumber(tok.Text); ok {
					return emit(ti, bi, n, 3, "weak_ep_dash")
				}
			}
		}
	}

	// 2. 独立方括号纯数字
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Bracket != lexer.BracketSquare || b.Role != lexer.RoleUnknown || b.TokenCount() != 1 {
			continue
		}
		tok := &doc.Tokens[b.TokStart]
		if tok.Kind != ruleset.KindUnknown {
			continue
		}
		if n, ok := annotator.ParseEpisodeNumber(tok.Text); ok {
			doc.Blocks[bi].Role = lexer.RoleEpisode
			return emit(b.TokStart, bi, n, 2, "weak_ep_bracket")
		}
	}

	// 3. 裸文本块末尾（跳过技术词）的孤立数字
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Enclosed() || b.Role != lexer.RoleUnknown {
			continue
		}
		for ti := b.TokEnd - 1; ti > b.TokStart; ti-- {
			tok := &doc.Tokens[ti]
			if tok.Kind.IsRightAnchor() {
				continue
			}
			if tok.Kind == ruleset.KindUnknown {
				if n, ok := annotator.ParseEpisodeNumber(tok.Text); ok {
					return emit(ti, bi, n, 1, "weak_ep_tail")
				}
			}
			break
		}
	}
	return -1
}

// fallbackLeadingGroup 开头的未知方括号块，若其后仍有标题承载区，则视为字幕组
func fallbackLeadingGroup(doc *lexer.Document, bag *annotator.CandidateBag) {
	cand := -1
	for bi := 0; bi < len(doc.Blocks) && bi <= 2; bi++ {
		b := &doc.Blocks[bi]
		if !b.Enclosed() {
			break
		}
		if b.Role == lexer.RoleNoise || b.Role == lexer.RoleTech || b.Role == lexer.RoleAlias || doc.BlockAllKnown(bi) {
			continue
		}
		if b.Bracket == lexer.BracketSquare && b.Role == lexer.RoleUnknown {
			cand = bi
		}
		break
	}
	if cand < 0 {
		return
	}
	b0 := &doc.Blocks[cand]
	for ti := b0.TokStart; ti < b0.TokEnd; ti++ {
		if doc.Tokens[ti].Kind != ruleset.KindUnknown {
			return
		}
	}
	hasLaterTitle := false
	for bi := cand + 1; bi < len(doc.Blocks); bi++ {
		r := doc.Blocks[bi].Role
		if skipRole(r) || r == lexer.RoleEpisode {
			continue
		}
		if doc.BlockHasUnknown(bi) {
			hasLaterTitle = true
			break
		}
	}
	if !hasLaterTitle {
		return
	}

	var groups []string
	for _, part := range strings.Split(b0.Raw, "&") {
		if g := strings.TrimSpace(part); g != "" {
			groups = append(groups, g)
		}
	}
	if len(groups) > 0 {
		doc.MarkBlock(cand, lexer.RoleGroup, ruleset.KindGroup, lexer.ConfWeak, "group_fallback")
		bag.Groups = append(bag.Groups, annotator.GroupCandidate{
			Values: groups, BlockIdx: cand, TokIdx: b0.TokStart, Conf: lexer.ConfWeak, Reason: "group_fallback",
		})
	}
}
