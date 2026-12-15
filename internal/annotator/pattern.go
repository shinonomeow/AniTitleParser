package annotator

import (
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// PatternAnnotator 用规则中的形状模板标注季度、集数、合集、版本与噪声。
// 具体接受哪些写法完全由 [[pattern]] 决定，这里只负责逐词元尝试并发射候选。
type PatternAnnotator struct{}

func (PatternAnnotator) Annotate(doc *lexer.Document, rules *ruleset.Compiled, bag *CandidateBag) {
	for bi := range doc.Blocks {
		b := &doc.Blocks[bi]
		if b.Role == lexer.RoleNoise || b.Role == lexer.RoleGroup || b.Role == lexer.RoleAlias {
			continue
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			p, m, ok := firstMatch(doc, b, ti, rules.Patterns())
			if !ok {
				continue
			}
			emitPattern(doc, bag, p, &m, bi, ti, p.TokenCount())
			ti += p.TokenCount() - 1 // 多词元模板跳过已消费的词元
		}
	}
}

// firstMatch 从第 ti 个词元开始，按声明顺序找第一个命中的模板
func firstMatch(doc *lexer.Document, b *lexer.Block, ti int, patterns []*ruleset.Pattern) (*ruleset.Pattern, ruleset.PatternMatch, bool) {
	for _, p := range patterns {
		last := ti + p.TokenCount() - 1
		if last >= b.TokEnd || !allFree(doc, ti, last) {
			continue
		}
		// 多词元模板匹配原文，保留中间的空格 / 下划线
		text := doc.Cleaned[doc.Tokens[ti].Start:doc.Tokens[last].End]
		if m, ok := p.Match(text); ok {
			return p, m, true
		}
	}
	return nil, ruleset.PatternMatch{}, false
}

// allFree 第 from..to 个词元都尚未被标注
func allFree(doc *lexer.Document, from, to int) bool {
	for ti := from; ti <= to; ti++ {
		t := &doc.Tokens[ti]
		if t.Kind != ruleset.KindUnknown {
			return false
		}
	}
	return true
}

func emitPattern(doc *lexer.Document, bag *CandidateBag, p *ruleset.Pattern, m *ruleset.PatternMatch, bi, ti, n int) {
	reason := p.Source
	conf := lexer.ConfStrong
	if p.Kind == ruleset.KindEpisode && m.HasSeason {
		conf = lexer.ConfExplicit // S01E02 这类同时给出季与集的写法
	}
	for k := 0; k < n; k++ {
		doc.SetToken(ti+k, p.Kind, conf, reason)
	}
	raw := doc.Cleaned[doc.Tokens[ti].Start:doc.Tokens[ti+n-1].End]

	if m.HasSeason {
		bag.Seasons = append(bag.Seasons, SeasonCandidate{
			Value: m.Season, Raw: raw, TokStart: ti, TokEnd: ti + n,
			Conf: lexer.ConfStrong, Reason: reason,
		})
	}
	switch p.Kind {
	case ruleset.KindEpisode:
		bag.Episodes = append(bag.Episodes, EpisodeCandidate{
			Value: m.Episode, Raw: m.EpisodeRaw, Point5: m.Point5, Version: m.Version, Tag: p.Tag,
			TokIdx: ti, BlockIdx: bi, Conf: conf, Reason: reason,
		})
	case ruleset.KindCollection:
		c := CollectionCandidate{Tag: p.Tag, TokIdx: ti, Conf: conf, Reason: reason}
		if m.HasEnd {
			c.Start, c.End = m.Episode, m.EpisodeEnd
		}
		bag.Collections = append(bag.Collections, c)
	case ruleset.KindVersion:
		bag.Versions = append(bag.Versions, VersionCandidate{
			Value: m.Version, TokIdx: ti, Conf: conf, Reason: reason,
		})
	}
}

// ParseEpisodeNumber 解析纯数字集数（排除 4 位年份），用于无形状标记的弱集数推断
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
