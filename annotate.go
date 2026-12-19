package anititleparser

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

type groupCandidate struct {
	values []string
	conf   confidence
}

type seasonCandidate struct {
	value int
	raw   string
	pos   int
	conf  confidence
}

type episodeCandidate struct {
	value    int
	raw      string
	point5   bool
	version  int
	tag      string
	pos      int
	priority int
	conf     confidence
}

type collectionCandidate struct {
	start int
	end   int
	tag   string
	pos   int
	conf  confidence
}

type versionCandidate struct {
	value int
	pos   int
	conf  confidence
}

type mediaCandidate struct {
	kind  ruleset.TokenKind
	value string
	year  int
	pos   int
	conf  confidence
}

type candidateBag struct {
	groups      []groupCandidate
	seasons     []seasonCandidate
	episodes    []episodeCandidate
	collections []collectionCandidate
	versions    []versionCandidate
	media       []mediaCandidate
}

func (b *candidateBag) addDictValues(pos int, e ruleset.DictEntry, conf confidence) {
	if e.Kind == ruleset.KindNoise {
		return
	}
	for _, v := range e.Values {
		if v.Norm != "" {
			b.media = append(b.media, mediaCandidate{
				kind: v.Kind, value: v.Norm, pos: pos, conf: conf,
			})
		}
	}
}

// annotateWholeBlocks 在块内细化前先识别整块级的别名、噪声、字幕组与标签/年份，命中即不再细分
func annotateWholeBlocks(doc *document, rules *ruleset.Compiled, bag *candidateBag) {
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if !b.enclosed() || b.Bracket == bracketBrace {
			continue
		}
		if rules.IsNoiseBlock(b.Text) {
			doc.setBlock(bi, ruleset.KindNoise, confStrong)
			continue
		}
		if bi <= 2 && b.Bracket == bracketSquare {
			if canon, ok := rules.LookupGroup(b.Text); ok {
				doc.setBlock(bi, ruleset.KindGroup, confExplicit)
				bag.groups = append(bag.groups, groupCandidate{values: []string{canon}, conf: confExplicit})
				continue
			}
			if strings.ContainsAny(b.Text, "&＆") {
				if groups, ok := matchJointGroup(b.Text, rules); ok {
					doc.setBlock(bi, ruleset.KindGroup, confExplicit)
					bag.groups = append(bag.groups, groupCandidate{values: groups, conf: confExplicit})
					continue
				}
			}
			if rules.HasGroupSuffix(b.Text) {
				doc.setBlock(bi, ruleset.KindGroup, confStrong)
				bag.groups = append(bag.groups, groupCandidate{values: []string{b.Text}, conf: confStrong})
				continue
			}
		}
		if e, ok := rules.LookupDict(b.Text); ok && e.Kind == ruleset.KindTag {
			doc.setBlock(bi, ruleset.KindTag, confStrong)
			bag.addDictValues(b.Start, e, confStrong)
			continue
		}
		if y, ok := parseYear(b.Text); ok {
			doc.setBlock(bi, ruleset.KindYear, confStrong)
			bag.media = append(bag.media, mediaCandidate{kind: ruleset.KindYear, year: y, pos: b.Start, conf: confStrong})
		}
	}
}

func annotate(doc *document, rules *ruleset.Compiled, bag *candidateBag) {
	annotateNoise(doc, rules)
	annotateMedia(doc, rules, bag)
	annotatePatterns(doc, rules, bag)
}

func annotateNoise(doc *document, rules *ruleset.Compiled) {
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if b.Bracket == bracketBrace || b.Kind != ruleset.KindUnknown {
			continue
		}
		if rules.IsNoiseText(b.Text) {
			doc.setBlock(bi, ruleset.KindNoise, confStrong)
		}
	}
}

func matchJointGroup(raw string, rules *ruleset.Compiled) ([]string, bool) {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == '&' || r == '＆' })
	if len(parts) < 2 {
		return nil, false
	}
	matchedKnown := 0
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		tr := strings.TrimSpace(part)
		if tr == "" {
			return nil, false
		}
		if canon, ok := rules.LookupGroup(tr); ok {
			matchedKnown++
			out = append(out, canon)
			continue
		}
		if !rules.HasGroupSuffix(tr) {
			if _, isDict := rules.LookupDict(tr); isDict {
				return nil, false
			}
		}
		out = append(out, tr)
	}
	return out, matchedKnown > 0
}

func annotateMedia(doc *document, rules *ruleset.Compiled, bag *candidateBag) {
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if skipBlock(b) {
			continue
		}
		if entry, ok := rules.LookupDict(b.Text); ok {
			if !entry.StrictContext || b.enclosed() {
				doc.setBlock(bi, entry.Kind, confStrong)
				bag.addDictValues(b.Start, entry, confStrong)
			}
			continue
		}
		if y, ok := isReleaseDate(b.Text); ok {
			doc.setBlock(bi, ruleset.KindDate, confStrong)
			bag.media = append(bag.media, mediaCandidate{kind: ruleset.KindDate, value: b.Text, year: y, pos: b.Start, conf: confStrong})
		}
	}
}

func annotatePatterns(doc *document, rules *ruleset.Compiled, bag *candidateBag) {
	patterns := rules.Patterns()
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if skipBlock(b) {
			continue
		}
		for _, p := range patterns {
			if m, ok := p.Match(b.Text); ok {
				emitPattern(doc, bag, p, &m, bi)
				break
			}
		}
	}
}

func emitPattern(doc *document, bag *candidateBag, p *ruleset.Pattern, m *ruleset.PatternMatch, bi int) {
	conf := confStrong
	if p.Kind == ruleset.KindEpisode && m.HasSeason {
		conf = confExplicit
	}
	doc.setBlock(bi, p.Kind, conf)
	b := doc.blocks[bi]

	if m.HasSeason {
		bag.seasons = append(bag.seasons, seasonCandidate{
			value: m.Season, raw: b.Text, pos: b.Start, conf: confStrong,
		})
	}
	switch p.Kind {
	case ruleset.KindEpisode:
		bag.episodes = append(bag.episodes, episodeCandidate{
			value: m.Episode, raw: m.EpisodeRaw, point5: m.Point5, version: m.Version,
			tag: p.Tag, pos: b.Start, conf: conf,
		})
	case ruleset.KindCollection:
		c := collectionCandidate{tag: p.Tag, pos: b.Start, conf: conf}
		if m.HasEnd {
			c.start, c.end = m.Episode, m.EpisodeEnd
		}
		bag.collections = append(bag.collections, c)
	case ruleset.KindVersion:
		bag.versions = append(bag.versions, versionCandidate{
			value: m.Version, pos: b.Start, conf: conf,
		})
	}
}

func skipBlock(b *Block) bool {
	return b.Bracket == bracketBrace || b.Kind != ruleset.KindUnknown
}

func parseYear(s string) (int, bool) {
	if len(s) != 4 {
		return 0, false
	}
	y, ok := parseUint(s)
	return y, ok && y >= 1950 && y <= 2099
}

func parseEpisodeNumber(s string) (int, bool) {
	if len(s) == 0 || len(s) > 4 {
		return 0, false
	}
	n, ok := parseUint(s)
	if !ok || !ruleset.ValidEpisode(n, s) {
		return 0, false
	}
	return n, true
}
