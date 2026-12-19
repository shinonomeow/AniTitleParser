package anititleparser

import (
	"slices"
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// disambiguate 定位首个右锚点、激活锚点后 weak 词、做基础纯数字集数推断与开头组名兜底
func disambiguate(doc *document, bag *candidateBag) int {
	anchor := findPrimaryAnchor(doc)

	if anchor >= 0 {
		for _, ctx := range bag.contextual {
			if ctx.tokIdx <= anchor || skipBlockRole(doc.blocks[ctx.blockIdx].role) || doc.tokens[ctx.tokIdx].kind != ruleset.KindUnknown {
				continue
			}
			doc.setToken(ctx.tokIdx, ctx.entry.Kind, confContextual, "post_anchor")
			bag.addDictValues(ctx.tokIdx, ctx.entry, confContextual)
		}
	}

	if len(bag.collections) == 0 && len(bag.episodes) == 0 {
		if ti := findWeakEpisode(doc, bag); ti >= 0 && (anchor < 0 || ti < anchor) {
			anchor = ti
		}
	}

	if len(bag.groups) == 0 && len(doc.blocks) >= 2 {
		fallbackLeadingGroup(doc, bag)
	}
	return anchor
}

func findPrimaryAnchor(doc *document) int {
	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if skipBlockRole(b.role) {
			continue
		}
		for ti := b.tokStart; ti < b.tokEnd; ti++ {
			if doc.tokens[ti].kind.IsRightAnchor() {
				return ti
			}
		}
	}
	return -1
}

// findWeakEpisode 基础纯数字集数推断：1) "标题 - 01"  2) 独立方括号 "[01]"  3) 裸文本末尾数字
func findWeakEpisode(doc *document, bag *candidateBag) int {
	emit := func(ti, n, prio int, reason string) int {
		doc.setToken(ti, ruleset.KindEpisode, confWeak, reason)
		bag.episodes = append(bag.episodes, episodeCandidate{
			value: n, raw: doc.tokens[ti].text, tokIdx: ti, priority: prio, conf: confWeak,
		})
		return ti
	}

	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if b.enclosed() || b.role != roleUnknown {
			continue
		}
		for ti := b.tokStart; ti < b.tokEnd; ti++ {
			tok := &doc.tokens[ti]
			if tok.kind != ruleset.KindUnknown || tok.delimPrev != delimDash {
				continue
			}
			if ti == b.tokEnd-1 || doc.tokens[ti+1].kind.IsRightAnchor() {
				if n, ok := parseEpisodeNumber(tok.text); ok {
					return emit(ti, n, 3, "weak_ep_dash")
				}
			}
		}
	}

	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if b.bracket != bracketSquare || b.role != roleUnknown || b.tokenCount() != 1 {
			continue
		}
		tok := &doc.tokens[b.tokStart]
		if tok.kind == ruleset.KindUnknown {
			if n, ok := parseEpisodeNumber(tok.text); ok {
				doc.blocks[bi].role = roleEpisode
				return emit(b.tokStart, n, 2, "weak_ep_bracket")
			}
		}
	}

	for bi := range doc.blocks {
		b := &doc.blocks[bi]
		if b.enclosed() || b.role != roleUnknown {
			continue
		}
		for ti := b.tokEnd - 1; ti > b.tokStart; ti-- {
			tok := &doc.tokens[ti]
			if tok.kind.IsRightAnchor() {
				continue
			}
			if tok.kind == ruleset.KindUnknown {
				if n, ok := parseEpisodeNumber(tok.text); ok {
					return emit(ti, n, 1, "weak_ep_tail")
				}
			}
			break
		}
	}
	return -1
}

// fallbackLeadingGroup 开头的未知方括号块，若其后仍有标题块，则作为字幕组
func fallbackLeadingGroup(doc *document, bag *candidateBag) {
	cand := -1
	for bi := 0; bi < len(doc.blocks) && bi <= 2; bi++ {
		b := &doc.blocks[bi]
		if !b.enclosed() {
			break
		}
		if b.role == roleNoise || b.role == roleTech || b.role == roleAlias || doc.blockAllKnown(bi) {
			continue
		}
		if b.bracket == bracketSquare && b.role == roleUnknown {
			cand = bi
		}
		break
	}
	if cand < 0 {
		return
	}
	b0 := &doc.blocks[cand]
	for ti := b0.tokStart; ti < b0.tokEnd; ti++ {
		if doc.tokens[ti].kind != ruleset.KindUnknown {
			return
		}
	}
	hasLaterTitle := false
	for bi := cand + 1; bi < len(doc.blocks); bi++ {
		r := doc.blocks[bi].role
		if skipBlockRole(r) || r == roleEpisode {
			continue
		}
		if doc.blockHasUnknown(bi) {
			hasLaterTitle = true
			break
		}
	}
	if !hasLaterTitle {
		return
	}

	var groups []string
	for _, part := range strings.FieldsFunc(b0.raw, func(r rune) bool { return r == '&' || r == '＆' }) {
		if g := strings.TrimSpace(part); g != "" {
			groups = append(groups, g)
		}
	}
	if len(groups) > 0 {
		doc.markBlock(cand, roleGroup, ruleset.KindGroup, confWeak, "group_fallback")
		bag.groups = append(bag.groups, groupCandidate{values: groups, conf: confWeak})
	}
}

// selectFields 按置信度与位置优先级选出各元数据字段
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
			if s.conf > best.conf || (s.conf == best.conf && s.tokIdx < best.tokIdx) {
				best = s
			}
		}
		meta.Season = best.value
		meta.SeasonRaw = best.raw
	}

	if len(bag.collections) > 0 {
		best := bag.collections[0]
		for _, c := range bag.collections[1:] {
			if c.conf > best.conf || (c.conf == best.conf && c.tokIdx < best.tokIdx) {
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
				(e.conf == best.conf && e.priority == best.priority && e.tokIdx < best.tokIdx) {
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
			if v.conf > best.conf || (v.conf == best.conf && v.tokIdx < best.tokIdx) {
				best = v
			}
		}
		meta.Version = best.value
	}

	var (
		bestResConf   confidence
		bestSrcConf   confidence
		bestContConf  confidence
		bestDateConf  confidence
		bestYearConf  confidence
		bestResTokIdx = 1 << 30
		bestSrcTokIdx = 1 << 30
		bestContIdx   = 1 << 30
		bestDateIdx   = 1 << 30
		bestYearIdx   = 1 << 30
	)
	if meta.Container != "" {
		bestContConf = confExplicit
		bestContIdx = -1
	}

	for _, m := range bag.media {
		switch m.kind {
		case ruleset.KindResolution:
			if m.conf > bestResConf || (m.conf == bestResConf && m.tokIdx < bestResTokIdx) {
				bestResConf, bestResTokIdx, meta.Resolution = m.conf, m.tokIdx, m.value
			}
		case ruleset.KindSource:
			if m.conf > bestSrcConf || (m.conf == bestSrcConf && m.tokIdx < bestSrcTokIdx) {
				bestSrcConf, bestSrcTokIdx, meta.Source = m.conf, m.tokIdx, m.value
			}
		case ruleset.KindContainer:
			if m.conf > bestContConf || (m.conf == bestContConf && m.tokIdx < bestContIdx) {
				bestContConf, bestContIdx, meta.Container = m.conf, m.tokIdx, m.value
			}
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
			if m.conf > bestDateConf || (m.conf == bestDateConf && m.tokIdx < bestDateIdx) {
				bestDateConf, bestDateIdx, meta.ReleaseDate = m.conf, m.tokIdx, m.value
			}
			if m.year > 0 && (m.conf > bestYearConf || (m.conf == bestYearConf && m.tokIdx < bestYearIdx)) {
				bestYearConf, bestYearIdx, meta.Year = m.conf, m.tokIdx, m.year
			}
		case ruleset.KindYear:
			if m.year > 0 && (m.conf > bestYearConf || (m.conf == bestYearConf && m.tokIdx < bestYearIdx)) {
				bestYearConf, bestYearIdx, meta.Year = m.conf, m.tokIdx, m.year
			}
		}
	}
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
