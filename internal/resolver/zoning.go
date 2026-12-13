package resolver

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/annotator"
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// Disambiguate 执行 Stage 3：主锚点定位、strictContext 激活、弱特征消歧与字幕组位置兜底
// 返回主锚点词元索引（无锚点时为 -1）与提取到的单集副标题。
func Disambiguate(doc *lexer.Document, rules *ruleset.Compiled, bag *annotator.CandidateBag) (anchorTokIdx int, epTitle string) {
	// 1. 定位最左侧强右锚点
	anchorTokIdx = findPrimaryAnchor(doc)

	// 2. 激活主锚点之后的 strictContext 词典候选（取代旧 pass2bPostAnchorDict）
	if anchorTokIdx >= 0 && len(bag.Contextual) > 0 {
		for _, ctx := range bag.Contextual {
			if ctx.TokIdx <= anchorTokIdx {
				continue
			}
			b := &doc.Blocks[ctx.BlockIdx]
			if b.Role == lexer.RoleAlias || b.Role == lexer.RoleNoise || b.Role == lexer.RoleGroup {
				continue
			}
			if doc.Tokens[ctx.TokIdx].Kind != ruleset.KindUnknown {
				continue
			}
			doc.SetToken(ctx.TokIdx, ctx.Entry.Kind, lexer.ConfContextual, "post_anchor_strict")
			bag.AddDictValues(ctx.TokIdx, ctx.BlockIdx, ctx.Entry, lexer.ConfContextual, "post_anchor_strict")
		}
	}

	// 3. 紧跟集数后的绝对集数圆括号（如 17.5(65.5)）
	for bi := 1; bi < len(doc.Blocks); bi++ {
		b := &doc.Blocks[bi]
		if b.Bracket == lexer.BracketParen && b.TokenCount() == 1 {
			t0 := &doc.Tokens[b.TokStart]
			prev := &doc.Blocks[bi-1]
			if t0.Kind == ruleset.KindUnknown && annotator.IsNumberOrDecimal(t0.Text) &&
				prev.TokEnd > prev.TokStart && doc.Tokens[prev.TokEnd-1].Kind == ruleset.KindEpisode {
				doc.MarkBlock(bi, lexer.RoleNoise, ruleset.KindNoise, lexer.ConfStrong, "abs_ep_paren")
			}
		}
	}

	// 4. 若无强集数/合集，执行弱集数消歧
	if len(bag.Collections) == 0 && len(bag.Episodes) == 0 {
		if epTI := findWeakEpisode(doc, bag); epTI >= 0 {
			if anchorTokIdx < 0 || epTI < anchorTokIdx {
				anchorTokIdx = epTI
			}
		}
	}

	// 5. 无 'p' 后缀的独立分辨率括号（如 [12][1080]）
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Enclosed() && b.TokenCount() == 1 && doc.Tokens[b.TokStart].Kind == ruleset.KindUnknown {
			ti := b.TokStart
			if res, ok := annotator.BareResolutionHeight(doc.Tokens[ti].Text); ok {
				doc.MarkBlock(bi, lexer.RoleTech, ruleset.KindResolution, lexer.ConfContextual, "bare_res_height")
				bag.Media = append(bag.Media, annotator.MediaCandidate{
					Kind:     ruleset.KindResolution,
					Value:    res,
					TokIdx:   ti,
					BlockIdx: bi,
					Conf:     lexer.ConfContextual,
					Reason:   "bare_res_height",
				})
			}
		}
	}

	// 6. 弱季度：紧贴集数/合集之前的孤立数字 2..5（支持块内与跨单个块边界）
	if len(bag.Seasons) == 0 && (len(bag.Episodes) > 0 || len(bag.Collections) > 0) {
		findWeakSeason(doc, bag)
	}

	// 7. 单集副标题（如 [第1071集 工藤优作的推理秀（前篇）]）
	epTitle = extractEpisodeTitle(doc)

	// 8. 字幕组位置兜底（仅当候选组块之后仍有标题承载区时生效）
	if len(bag.Groups) == 0 && len(doc.Blocks) >= 2 {
		fallbackLeadingGroup(doc, bag)
	}

	return anchorTokIdx, epTitle
}

func findPrimaryAnchor(doc *lexer.Document) int {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleAlias || b.Role == lexer.RoleNoise || b.Role == lexer.RoleGroup {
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

func findWeakEpisode(doc *lexer.Document, bag *annotator.CandidateBag) int {
	// 优先级 3：裸文本中独立 '-' 引导的数字（如 " - 01"）
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Enclosed() || b.Role != lexer.RoleUnknown {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := &doc.Tokens[ti]
			if tok.Kind != ruleset.KindUnknown || tok.Protected || tok.DelimPrev != lexer.DelimDash {
				continue
			}
			// 保护下划线连接词组（如 FAIRY_TAIL - 100_YEARS_QUEST）
			if ti+1 < b.TokEnd && doc.Tokens[ti+1].Kind == ruleset.KindUnknown && doc.Tokens[ti+1].DelimPrev == lexer.DelimUnder {
				continue
			}
			if ti == b.TokEnd-1 || doc.Tokens[ti+1].Kind.IsRightAnchor() {
				if n, ok := annotator.ParseEpisodeNumber(tok.Text); ok {
					doc.SetToken(ti, ruleset.KindEpisode, lexer.ConfWeak, "weak_ep_dash")
					bag.Episodes = append(bag.Episodes, annotator.EpisodeCandidate{
						Value: n, Raw: tok.Text, TokIdx: ti, BlockIdx: bi,
						Priority: 3, Conf: lexer.ConfWeak, Reason: "weak_ep_dash",
					})
					return ti
				}
			}
		}
	}

	// 优先级 2：独立方括号纯数字（如 [22]）
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Bracket != lexer.BracketSquare || b.Role != lexer.RoleUnknown || b.TokenCount() != 1 {
			continue
		}
		ti := b.TokStart
		tok := &doc.Tokens[ti]
		if tok.Kind != ruleset.KindUnknown || tok.Protected {
			continue
		}
		if _, isRes := annotator.BareResolutionHeight(tok.Text); isRes {
			continue
		}
		if n, ok := annotator.ParseEpisodeNumber(tok.Text); ok {
			doc.MarkBlock(bi, lexer.RoleEpisode, ruleset.KindEpisode, lexer.ConfWeak, "weak_ep_bracket")
			bag.Episodes = append(bag.Episodes, annotator.EpisodeCandidate{
				Value: n, Raw: tok.Text, TokIdx: ti, BlockIdx: bi,
				Priority: 2, Conf: lexer.ConfWeak, Reason: "weak_ep_bracket",
			})
			return ti
		}
	}

	// 优先级 1：裸文本块末尾（或右锚点前）的孤立数字（如 "第二季 07" / "罗梅莉亚战记 09|..."）
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Enclosed() || b.Role != lexer.RoleUnknown {
			continue
		}
		for ti := b.TokEnd - 1; ti >= b.TokStart; ti-- {
			tok := &doc.Tokens[ti]
			if tok.Kind.IsRightAnchor() {
				continue
			}
			if tok.Kind != ruleset.KindUnknown || tok.Protected || ti == b.TokStart {
				break
			}
			if _, isRes := annotator.BareResolutionHeight(tok.Text); isRes {
				break
			}
			if n, ok := annotator.ParseEpisodeNumber(tok.Text); ok {
				doc.SetToken(ti, ruleset.KindEpisode, lexer.ConfWeak, "weak_ep_tail")
				bag.Episodes = append(bag.Episodes, annotator.EpisodeCandidate{
					Value: n, Raw: tok.Text, TokIdx: ti, BlockIdx: bi,
					Priority: 1, Conf: lexer.ConfWeak, Reason: "weak_ep_tail",
				})
				// 多语重复集数（如 "A 09|B 09|C 09"）一并标记
				for tj := b.TokStart + 1; tj < ti; tj++ {
					if doc.Tokens[tj].Kind == ruleset.KindUnknown && doc.Tokens[tj].Text == tok.Text &&
						tj+1 < b.TokEnd && doc.Tokens[tj+1].DelimPrev == lexer.DelimPipe {
						doc.SetToken(tj, ruleset.KindEpisode, lexer.ConfWeak, "weak_ep_repeat")
					}
				}
				return ti
			}
			break
		}
	}

	return -1
}

func findWeakSeason(doc *lexer.Document, bag *annotator.CandidateBag) {
	for ti := 1; ti < len(doc.Tokens); ti++ {
		tok := &doc.Tokens[ti]
		if tok.Kind != ruleset.KindEpisode && tok.Kind != ruleset.KindCollection {
			continue
		}
		b := &doc.Blocks[tok.BlockIdx]
		if b.Role == lexer.RoleNoise || b.Role == lexer.RoleGroup || b.Role == lexer.RoleAlias {
			continue
		}
		prevTI := ti - 1
		prev := &doc.Tokens[prevTI]
		if prev.BlockIdx != tok.BlockIdx {
			continue
		}
		if prev.Kind == ruleset.KindUnknown && !prev.Protected && prev.DelimPrev == lexer.DelimSpace && len(prev.Text) == 1 {
			if n, ok := lexer.ParseUint(prev.Text); ok && n >= 2 && n <= 5 {
				doc.SetToken(prevTI, ruleset.KindSeason, lexer.ConfWeak, "weak_season_digit")
				bag.Seasons = append(bag.Seasons, annotator.SeasonCandidate{
					Value: n, Raw: prev.Text, TokStart: prevTI, TokEnd: prevTI + 1,
					Conf: lexer.ConfWeak, Reason: "weak_season_digit",
				})
				return
			}
		}
	}
}

func extractEpisodeTitle(doc *lexer.Document) string {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if !b.Enclosed() || b.Role == lexer.RoleAlias || b.Role == lexer.RoleGroup || b.Role == lexer.RoleNoise {
			continue
		}
		if b.TokenCount() > 1 && doc.Tokens[b.TokStart].Kind == ruleset.KindEpisode {
			firstUnk, lastUnk := -1, -1
			for ti := b.TokStart + 1; ti < b.TokEnd; ti++ {
				if doc.Tokens[ti].Kind == ruleset.KindUnknown {
					if firstUnk < 0 {
						firstUnk = ti
					}
					lastUnk = ti
				}
			}
			if firstUnk >= 0 {
				b.Role = lexer.RoleEpisode
				return lexer.TrimTitlePunct(doc.Cleaned[doc.Tokens[firstUnk].Start:doc.Tokens[lastUnk].End])
			}
		}
	}
	return ""
}

func fallbackLeadingGroup(doc *lexer.Document, bag *annotator.CandidateBag) {
	candIdx := -1
	for bi := 0; bi < len(doc.Blocks) && bi <= 2; bi++ {
		b := &doc.Blocks[bi]
		if !b.Enclosed() {
			break
		}
		if b.Role == lexer.RoleNoise || b.Role == lexer.RoleTech || b.Role == lexer.RoleAlias {
			continue
		}
		if b.Bracket != lexer.BracketSquare || b.Role != lexer.RoleUnknown {
			break
		}
		if doc.BlockAllKnown(bi) {
			continue
		}
		candIdx = bi
		break
	}
	if candIdx < 0 {
		return
	}

	b0 := &doc.Blocks[candIdx]
	for ti := b0.TokStart; ti < b0.TokEnd; ti++ {
		if doc.Tokens[ti].Kind != ruleset.KindUnknown || doc.Tokens[ti].Protected {
			return
		}
	}

	hasLaterTitle := false
	for bi := candIdx + 1; bi < len(doc.Blocks); bi++ {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleAlias || b.Role == lexer.RoleNoise || b.Role == lexer.RoleEpisode || b.Role == lexer.RoleGroup {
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
		doc.MarkBlock(candIdx, lexer.RoleGroup, ruleset.KindGroup, lexer.ConfWeak, "group_fallback")
		bag.Groups = append(bag.Groups, annotator.GroupCandidate{
			Values:   groups,
			BlockIdx: candIdx,
			TokIdx:   b0.TokStart,
			Conf:     lexer.ConfWeak,
			Reason:   "group_fallback",
		})
	}
}
