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
	value  int
	raw    string
	tokIdx int
	conf   confidence
}

type episodeCandidate struct {
	value    int
	raw      string
	point5   bool
	version  int
	tag      string
	tokIdx   int
	priority int
	conf     confidence
}

type collectionCandidate struct {
	start  int
	end    int
	tag    string
	tokIdx int
	conf   confidence
}

type versionCandidate struct {
	value  int
	tokIdx int
	conf   confidence
}

type mediaCandidate struct {
	kind   ruleset.TokenKind
	value  string
	year   int
	tokIdx int
	conf   confidence
}

type contextualEntry struct {
	tokIdx   int
	blockIdx int
	entry    ruleset.DictEntry
}

type candidateBag struct {
	groups      []groupCandidate
	seasons     []seasonCandidate
	episodes    []episodeCandidate
	collections []collectionCandidate
	versions    []versionCandidate
	media       []mediaCandidate
	contextual  []contextualEntry
}

func (b *candidateBag) addDictValues(ti int, e ruleset.DictEntry, conf confidence) {
	if e.Kind == ruleset.KindNoise {
		return
	}
	for _, v := range e.Values {
		if v.Norm != "" {
			b.media = append(b.media, mediaCandidate{
				kind: v.Kind, value: v.Norm, tokIdx: ti, conf: conf,
			})
		}
	}
}

func annotate(doc *document, rules *ruleset.Compiled, bag *candidateBag) {
	annotateNoise(doc, rules)
	annotateGroups(doc, rules, bag)
	annotateMedia(doc, rules, bag)
	annotatePatterns(doc, rules, bag)
}

func annotateNoise(doc *document, rules *ruleset.Compiled) {
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if b.role == roleAlias {
			continue
		}
		if b.enclosed() && rules.IsNoiseBlock(b.raw) {
			doc.markBlock(bi, roleNoise, ruleset.KindNoise, confStrong, "noise_block")
			continue
		}
		for ti := b.tokStart; ti < b.tokEnd; ti++ {
			if doc.tokens[ti].kind == ruleset.KindUnknown && rules.IsNoiseText(doc.tokens[ti].text) {
				doc.setToken(ti, ruleset.KindNoise, confStrong, "noise_token")
			}
		}
	}
}

func annotateGroups(doc *document, rules *ruleset.Compiled, bag *candidateBag) {
	for bi := 0; bi < len(doc.blocks) && bi <= 2; bi++ {
		b := &doc.blocks[bi]
		if b.role != roleUnknown || b.bracket != bracketSquare {
			continue
		}
		if canon, ok := rules.LookupGroup(b.raw); ok {
			doc.markBlock(bi, roleGroup, ruleset.KindGroup, confExplicit, "known_group")
			bag.groups = append(bag.groups, groupCandidate{values: []string{canon}, conf: confExplicit})
			continue
		}
		if strings.ContainsAny(b.raw, "&＆") {
			if groups, ok := matchJointGroup(b.raw, rules); ok {
				doc.markBlock(bi, roleGroup, ruleset.KindGroup, confExplicit, "joint_group")
				bag.groups = append(bag.groups, groupCandidate{values: groups, conf: confExplicit})
				continue
			}
		}
		if rules.HasGroupSuffix(b.raw) && !rules.IsNoiseBlock(b.raw) {
			doc.markBlock(bi, roleGroup, ruleset.KindGroup, confStrong, "group_suffix")
			bag.groups = append(bag.groups, groupCandidate{values: []string{b.raw}, conf: confStrong})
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
		if skipBlockRole(b.role) {
			continue
		}
		if b.enclosed() && annotateWholeBlock(doc, bi, rules, bag) {
			continue
		}
		for ti := b.tokStart; ti < b.tokEnd; ti++ {
			tok := &doc.tokens[ti]
			if tok.kind != ruleset.KindUnknown {
				continue
			}
			if entry, ok := rules.LookupDict(tok.text); ok {
				if !entry.StrictContext || b.enclosed() {
					doc.setToken(ti, entry.Kind, confStrong, "dict")
					bag.addDictValues(ti, entry, confStrong)
				} else {
					bag.contextual = append(bag.contextual, contextualEntry{tokIdx: ti, blockIdx: bi, entry: entry})
				}
				continue
			}
			if y, ok := isReleaseDate(tok.text); ok {
				doc.setToken(ti, ruleset.KindDate, confStrong, "date")
				bag.media = append(bag.media, mediaCandidate{kind: ruleset.KindDate, value: tok.text, year: y, tokIdx: ti, conf: confStrong})
			}
		}
	}
}

func annotateWholeBlock(doc *document, bi int, rules *ruleset.Compiled, bag *candidateBag) bool {
	b := &doc.blocks[bi]
	if b.tokenCount() > 1 {
		if e, ok := rules.LookupDict(b.raw); ok && e.Kind == ruleset.KindTag {
			doc.markBlock(bi, roleTech, ruleset.KindTag, confStrong, "block_tag")
			bag.addDictValues(b.tokStart, e, confStrong)
			return true
		}
		return false
	}
	if b.tokenCount() == 1 {
		if y, ok := parseYear(doc.tokens[b.tokStart].text); ok {
			doc.markBlock(bi, roleTech, ruleset.KindYear, confStrong, "block_year")
			bag.media = append(bag.media, mediaCandidate{kind: ruleset.KindYear, year: y, tokIdx: b.tokStart, conf: confStrong})
			return true
		}
	}
	return false
}

func annotatePatterns(doc *document, rules *ruleset.Compiled, bag *candidateBag) {
	patterns := rules.Patterns()
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if skipBlockRole(b.role) {
			continue
		}
		for ti := b.tokStart; ti < b.tokEnd; ti++ {
			tok := &doc.tokens[ti]
			if tok.kind != ruleset.KindUnknown {
				continue
			}
			for _, p := range patterns {
				if m, ok := p.Match(tok.text); ok {
					emitPattern(doc, bag, p, &m, ti)
					break
				}
			}
		}
	}
}

func emitPattern(doc *document, bag *candidateBag, p *ruleset.Pattern, m *ruleset.PatternMatch, ti int) {
	conf := confStrong
	if p.Kind == ruleset.KindEpisode && m.HasSeason {
		conf = confExplicit
	}
	doc.setToken(ti, p.Kind, conf, p.Source)
	raw := doc.tokens[ti].text

	if m.HasSeason {
		bag.seasons = append(bag.seasons, seasonCandidate{
			value: m.Season, raw: raw, tokIdx: ti, conf: confStrong,
		})
	}
	switch p.Kind {
	case ruleset.KindEpisode:
		bag.episodes = append(bag.episodes, episodeCandidate{
			value: m.Episode, raw: m.EpisodeRaw, point5: m.Point5, version: m.Version,
			tag: p.Tag, tokIdx: ti, conf: conf,
		})
	case ruleset.KindCollection:
		c := collectionCandidate{tag: p.Tag, tokIdx: ti, conf: conf}
		if m.HasEnd {
			c.start, c.end = m.Episode, m.EpisodeEnd
		}
		bag.collections = append(bag.collections, c)
	case ruleset.KindVersion:
		bag.versions = append(bag.versions, versionCandidate{
			value: m.Version, tokIdx: ti, conf: conf,
		})
	}
}

func skipBlockRole(r blockRole) bool {
	return r == roleAlias || r == roleNoise || r == roleGroup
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
