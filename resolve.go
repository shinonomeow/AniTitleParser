package anititleparser

import (
	"slices"
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// disambiguate 定位首个右锚点、激活锚点后 weak 词、做基础纯数字集数推断与开头组名兜底
func disambiguate(doc *document, rules *ruleset.Compiled, bag *candidateBag) {
	if anchor := findPrimaryAnchor(doc); anchor >= 0 {
		for bi := anchor + 1; bi < len(doc.blocks); bi++ {
			b := &doc.blocks[bi]
			if skipBlock(b) {
				continue
			}
			if entry, ok := rules.LookupDict(b.Text); ok && entry.StrictContext {
				doc.setBlock(bi, entry.Kind, confContextual)
				bag.addDictValues(b.Start, entry, confContextual)
				continue
			}
			for _, p := range rules.Patterns() {
				if p.Kind == ruleset.KindYear && !p.Exact {
					if m, ok := p.Match(b.Text); ok {
						doc.setBlock(bi, ruleset.KindYear, confContextual)
						bag.media = append(bag.media, mediaCandidate{
							kind: ruleset.KindYear, year: m.Year, pos: b.Start, conf: confContextual,
						})
						break
					}
				}
			}
		}
	}

	if len(bag.collections) == 0 && len(bag.episodes) == 0 {
		findWeakEpisode(doc, bag)
	}

	if len(bag.groups) == 0 && len(doc.blocks) >= 2 {
		fallbackLeadingGroup(doc, bag)
	}
}

func findPrimaryAnchor(doc *document) int {
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if b.Kind == ruleset.KindGroup {
			continue
		}
		if b.Kind.IsRightAnchor() {
			return bi
		}
	}
	return -1
}

// findWeakEpisode 基础纯数字集数推断：1) "标题 - 01"  2) 独立方括号 "[01]"  3) 裸文本末尾数字
func findWeakEpisode(doc *document, bag *candidateBag) {
	emit := func(bi, n, prio int) {
		doc.setBlock(bi, ruleset.KindEpisode, confWeak)
		bag.episodes = append(bag.episodes, episodeCandidate{
			value: n, raw: doc.blocks[bi].Text, pos: doc.blocks[bi].Start, priority: prio, conf: confWeak,
		})
	}

	for start := 0; start < len(doc.blocks); {
		_, end := doc.unitRange(start)
		if !doc.blocks[start].enclosed() {
			for bi := start; bi < end; bi++ {
				b := &doc.blocks[bi]
				if b.Kind != ruleset.KindUnknown || b.DelimPrev != delimDash {
					continue
				}
				if bi == end-1 || doc.blocks[bi+1].Kind.IsRightAnchor() {
					if n, ok := parseEpisodeNumber(b.Text); ok {
						emit(bi, n, 3)
						return
					}
				}
			}
		}
		start = end
	}

	for start := 0; start < len(doc.blocks); {
		_, end := doc.unitRange(start)
		if end-start == 1 && doc.blocks[start].Bracket == bracketSquare && doc.blocks[start].Kind == ruleset.KindUnknown {
			if n, ok := parseEpisodeNumber(doc.blocks[start].Text); ok {
				emit(start, n, 2)
				return
			}
		}
		start = end
	}

	for start := 0; start < len(doc.blocks); {
		_, end := doc.unitRange(start)
		if !doc.blocks[start].enclosed() {
			for bi := end - 1; bi > start; bi-- {
				b := &doc.blocks[bi]
				if b.Kind.IsRightAnchor() {
					continue
				}
				if b.Kind == ruleset.KindUnknown {
					if n, ok := parseEpisodeNumber(b.Text); ok {
						emit(bi, n, 1)
						return
					}
				}
				break
			}
		}
		start = end
	}
}

// fallbackLeadingGroup 开头的未知方括号单元，若其后仍有标题内容，则作为字幕组
func fallbackLeadingGroup(doc *document, bag *candidateBag) {
	candStart, candEnd := -1, -1
	unitIdx := 0
	for start := 0; start < len(doc.blocks) && unitIdx <= 2; unitIdx++ {
		_, end := doc.unitRange(start)
		b0 := doc.blocks[start]
		if !b0.enclosed() {
			break
		}
		if doc.rangeAllKnown(start, end) {
			start = end
			continue
		}
		if b0.Bracket == bracketSquare && doc.rangeAllUnknown(start, end) {
			candStart, candEnd = start, end
		}
		break
	}
	if candStart < 0 {
		return
	}

	hasLaterTitle := false
	for start := candEnd; start < len(doc.blocks); {
		_, end := doc.unitRange(start)
		if doc.rangeHasUnknown(start, end) {
			hasLaterTitle = true
			break
		}
		start = end
	}
	if !hasLaterTitle {
		return
	}

	raw := doc.cleaned[doc.blocks[candStart].Start:doc.blocks[candEnd-1].End]
	var groups []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == '&' || r == '＆' }) {
		if g := strings.TrimSpace(part); g != "" {
			groups = append(groups, g)
		}
	}
	if len(groups) > 0 {
		for bi := candStart; bi < candEnd; bi++ {
			doc.setBlock(bi, ruleset.KindGroup, confWeak)
		}
		bag.groups = append(bag.groups, groupCandidate{values: groups, conf: confWeak})
	}
}

type bestVal[T any] struct {
	conf confidence
	pos  int
	val  T
}

func (b *bestVal[T]) pick(conf confidence, pos int, val T) {
	if conf > b.conf || (conf == b.conf && pos < b.pos) {
		b.conf, b.pos, b.val = conf, pos, val
	}
}

// selectFields 按置信度与原串位置优先级选出各元数据字段
func selectFields(rules *ruleset.Compiled, bag *candidateBag, meta *Metadata) {
	if len(bag.groups) > 0 {
		bestConf := confNone
		for _, g := range bag.groups {
			if g.conf > bestConf {
				bestConf = g.conf
			}
		}
		for _, g := range bag.groups {
			if g.conf == bestConf {
				for _, v := range g.values {
					meta.Groups = appendUniqueStr(meta.Groups, v)
				}
			}
		}
	}

	if len(bag.seasons) > 0 {
		best := bag.seasons[0]
		for _, s := range bag.seasons[1:] {
			if s.conf > best.conf || (s.conf == best.conf && s.pos < best.pos) {
				best = s
			}
		}
		meta.Season = best.value
		meta.SeasonRaw = best.raw
	}

	if len(bag.collections) > 0 {
		best := bag.collections[0]
		for _, c := range bag.collections[1:] {
			if c.conf > best.conf || (c.conf == best.conf && c.pos < best.pos) {
				best = c
			}
		}
		meta.Collection = true
		meta.EpisodeStart = best.start
		meta.EpisodeEnd = best.end
		meta.Episode = 0
		for _, c := range bag.collections {
			meta.Tags = appendUniqueStr(meta.Tags, c.tag)
		}
	}

	if !meta.Collection && len(bag.episodes) > 0 {
		best := bag.episodes[0]
		for _, e := range bag.episodes[1:] {
			if e.conf > best.conf ||
				(e.conf == best.conf && e.priority > best.priority) ||
				(e.conf == best.conf && e.priority == best.priority && e.pos < best.pos) {
				best = e
			}
		}
		meta.Episode = best.value
		meta.EpisodeRaw = best.raw
		meta.Point5 = best.point5
		if best.version > 0 {
			meta.Version = best.version
		}
	}
	for _, e := range bag.episodes {
		if e.version > 0 && meta.Version == 0 {
			meta.Version = e.version
		}
		meta.Tags = appendUniqueStr(meta.Tags, e.tag)
	}

	if meta.Version == 0 && len(bag.versions) > 0 {
		best := bag.versions[0]
		for _, v := range bag.versions[1:] {
			if v.conf > best.conf || (v.conf == best.conf && v.pos < best.pos) {
				best = v
			}
		}
		meta.Version = best.value
	}

	const inf = 1 << 30
	res := bestVal[string]{pos: inf}
	src := bestVal[string]{pos: inf}
	cont := bestVal[string]{pos: inf, val: meta.Container}
	if meta.Container != "" {
		cont.conf, cont.pos = confExplicit, -1
	}
	date := bestVal[string]{pos: inf}
	year := bestVal[int]{pos: inf}

	for _, m := range bag.media {
		switch m.kind {
		case ruleset.KindResolution:
			res.pick(m.conf, m.pos, m.value)
		case ruleset.KindSource:
			src.pick(m.conf, m.pos, m.value)
		case ruleset.KindContainer:
			cont.pick(m.conf, m.pos, m.value)
		case ruleset.KindVideo:
			meta.VideoCodecs = appendUniqueStr(meta.VideoCodecs, m.value)
		case ruleset.KindAudio:
			meta.AudioCodecs = appendUniqueStr(meta.AudioCodecs, m.value)
		case ruleset.KindSubLang:
			addSubLang(meta, m.value, rules)
		case ruleset.KindSubType:
			if m.value != "" && (meta.SubType == "" || rules.SubTypePriority(m.value) > rules.SubTypePriority(meta.SubType)) {
				meta.SubType = m.value
			}
		case ruleset.KindTag:
			meta.Tags = appendUniqueStr(meta.Tags, m.value)
		case ruleset.KindDate:
			date.pick(m.conf, m.pos, m.value)
			if m.year > 0 {
				year.pick(m.conf, m.pos, m.year)
			}
		case ruleset.KindYear:
			if m.year > 0 {
				year.pick(m.conf, m.pos, m.year)
			}
		}
	}

	meta.Resolution = res.val
	meta.Source = src.val
	meta.Container = cont.val
	meta.ReleaseDate = date.val
	meta.Year = year.val
}

func addSubLang(meta *Metadata, lang string, rules *ruleset.Compiled) {
	if lang == "" || slices.Contains(meta.SubLangs, lang) {
		return
	}
	meta.SubLangs = append(meta.SubLangs, lang)
	for i := len(meta.SubLangs) - 1; i > 0; i-- {
		if rules.SubLangOrder(meta.SubLangs[i]) < rules.SubLangOrder(meta.SubLangs[i-1]) {
			meta.SubLangs[i], meta.SubLangs[i-1] = meta.SubLangs[i-1], meta.SubLangs[i]
		}
	}
}

func appendUniqueStr(dst []string, val string) []string {
	if val == "" || slices.Contains(dst, val) {
		return dst
	}
	return append(dst, val)
}
