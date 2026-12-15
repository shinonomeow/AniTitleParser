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
			tok := &doc.Tokens[ti]
			if tok.Kind != ruleset.KindUnknown {
				continue
			}
			if p, m, ok := firstMatch(tok.Text, rules.Patterns()); ok {
				emitPattern(doc, bag, p, &m, bi, ti)
			}
		}
	}
}

// firstMatch 按声明顺序找第一个命中的模板
func firstMatch(text string, patterns []*ruleset.Pattern) (*ruleset.Pattern, ruleset.PatternMatch, bool) {
	for _, p := range patterns {
		if m, ok := p.Match(text); ok {
			return p, m, true
		}
	}
	return nil, ruleset.PatternMatch{}, false
}

func emitPattern(doc *lexer.Document, bag *CandidateBag, p *ruleset.Pattern, m *ruleset.PatternMatch, bi, ti int) {
	reason := p.Source
	conf := lexer.ConfStrong
	if p.Kind == ruleset.KindEpisode && m.HasSeason {
		conf = lexer.ConfExplicit // S01E02 这类同时给出季与集的写法
	}
	doc.SetToken(ti, p.Kind, conf, reason)
	raw := doc.Tokens[ti].Text

	if m.HasSeason {
		bag.Seasons = append(bag.Seasons, SeasonCandidate{
			Value: m.Season, Raw: raw, TokStart: ti, TokEnd: ti + 1,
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
