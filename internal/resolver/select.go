package resolver

import (
	"github.com/shinonomeow/AniTitleParser/internal/annotator"
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// Select 按置信度与位置优先级裁决 CandidateBag，填充结构化 Result
func Select(rules *ruleset.Compiled, bag *annotator.CandidateBag, epTitle string, res *Result) {
	if epTitle != "" {
		res.EpisodeTitle = epTitle
	}

	// 1. 字幕组（优先采用高置信度候选；多个同级已知组可累加去重）
	if len(bag.Groups) > 0 {
		bestConf := lexer.ConfNone
		for _, g := range bag.Groups {
			if g.Conf > bestConf {
				bestConf = g.Conf
			}
		}
		for _, g := range bag.Groups {
			if g.Conf == bestConf {
				for _, v := range g.Values {
					res.Groups = appendUnique(res.Groups, v)
				}
			}
		}
	}

	// 2. 季度（置信度最高优先，同级按最先出现）
	if len(bag.Seasons) > 0 {
		best := bag.Seasons[0]
		for _, s := range bag.Seasons[1:] {
			if s.Conf > best.Conf || (s.Conf == best.Conf && s.TokStart < best.TokStart) {
				best = s
			}
		}
		res.Season = best.Value
		res.SeasonRaw = best.Raw
	}

	// 3. 合集（存在合集候选时优先于单集）
	if len(bag.Collections) > 0 {
		best := bag.Collections[0]
		for _, c := range bag.Collections[1:] {
			if c.Conf > best.Conf || (c.Conf == best.Conf && c.TokIdx < best.TokIdx) {
				best = c
			}
		}
		res.Collection = true
		res.EpisodeStart = best.Start
		res.EpisodeEnd = best.End
		res.Episode = 0
		for _, c := range bag.Collections {
			res.Tags = appendUnique(res.Tags, c.Tag)
		}
	}

	// 4. 单集集数（非合集时按置信度 > 优先级 > 位置裁决）
	if !res.Collection && len(bag.Episodes) > 0 {
		best := bag.Episodes[0]
		for _, e := range bag.Episodes[1:] {
			if e.Conf > best.Conf ||
				(e.Conf == best.Conf && e.Priority > best.Priority) ||
				(e.Conf == best.Conf && e.Priority == best.Priority && e.TokIdx < best.TokIdx) {
				best = e
			}
		}
		res.Episode = best.Value
		res.EpisodeRaw = best.Raw
		res.Point5 = best.Point5
		if best.Version > 1 {
			res.Version = best.Version
		}
	}
	for _, e := range bag.Episodes {
		if e.Version > 1 && res.Version == 0 {
			res.Version = e.Version
		}
		res.Tags = appendUnique(res.Tags, e.Tag)
	}

	// 5. 独立版本号
	if res.Version == 0 && len(bag.Versions) > 0 {
		best := bag.Versions[0]
		for _, v := range bag.Versions[1:] {
			if v.Conf > best.Conf || (v.Conf == best.Conf && v.TokIdx < best.TokIdx) {
				best = v
			}
		}
		res.Version = best.Value
	}

	// 6. 媒体技术参数、日期、年份、字幕、标签
	var (
		bestResConf   lexer.Confidence
		bestSrcConf   lexer.Confidence
		bestContConf  lexer.Confidence
		bestDateConf  lexer.Confidence
		bestYearConf  lexer.Confidence
		bestResTokIdx = 1 << 30
		bestSrcTokIdx = 1 << 30
		bestContIdx   = 1 << 30
		bestDateIdx   = 1 << 30
		bestYearIdx   = 1 << 30
	)
	if res.Container != "" {
		// 扩展名容器视为 ConfExplicit
		bestContConf = lexer.ConfExplicit
		bestContIdx = -1
	}

	for _, m := range bag.Media {
		switch m.Kind {
		case ruleset.KindResolution:
			if m.Conf > bestResConf || (m.Conf == bestResConf && m.TokIdx < bestResTokIdx) {
				bestResConf, bestResTokIdx, res.Resolution = m.Conf, m.TokIdx, m.Value
			}
		case ruleset.KindSource:
			if m.Conf > bestSrcConf || (m.Conf == bestSrcConf && m.TokIdx < bestSrcTokIdx) {
				bestSrcConf, bestSrcTokIdx, res.Source = m.Conf, m.TokIdx, m.Value
			}
		case ruleset.KindContainer:
			if m.Conf > bestContConf || (m.Conf == bestContConf && m.TokIdx < bestContIdx) {
				bestContConf, bestContIdx, res.Container = m.Conf, m.TokIdx, m.Value
			}
		case ruleset.KindVideo:
			res.VideoCodecs = appendUnique(res.VideoCodecs, m.Value)
		case ruleset.KindAudio:
			res.AudioCodecs = appendUnique(res.AudioCodecs, m.Value)
		case ruleset.KindSubLang:
			addSubLang(res, m.Value, rules)
		case ruleset.KindSubType:
			addSubType(res, m.Value, rules)
		case ruleset.KindTag:
			res.Tags = appendUnique(res.Tags, m.Value)
		case ruleset.KindDate:
			if m.Conf > bestDateConf || (m.Conf == bestDateConf && m.TokIdx < bestDateIdx) {
				bestDateConf, bestDateIdx, res.ReleaseDate = m.Conf, m.TokIdx, m.Value
			}
			if m.Year > 0 && (m.Conf > bestYearConf || (m.Conf == bestYearConf && m.TokIdx < bestYearIdx)) {
				bestYearConf, bestYearIdx, res.Year = m.Conf, m.TokIdx, m.Year
			}
		case ruleset.KindYear:
			if m.Year > 0 && (m.Conf > bestYearConf || (m.Conf == bestYearConf && m.TokIdx < bestYearIdx)) {
				bestYearConf, bestYearIdx, res.Year = m.Conf, m.TokIdx, m.Year
			}
		}
	}
}

func addSubLang(res *Result, lang string, rules *ruleset.Compiled) {
	if lang == "" {
		return
	}
	for _, x := range res.SubLangs {
		if x == lang {
			return
		}
	}
	res.SubLangs = append(res.SubLangs, lang)
	for i := len(res.SubLangs) - 1; i > 0; i-- {
		if rules.SubLangOrder(res.SubLangs[i]) < rules.SubLangOrder(res.SubLangs[i-1]) {
			res.SubLangs[i], res.SubLangs[i-1] = res.SubLangs[i-1], res.SubLangs[i]
		}
	}
}

func addSubType(res *Result, typ string, rules *ruleset.Compiled) {
	if typ == "" {
		return
	}
	if res.SubType == "" || rules.SubTypePriority(typ) > rules.SubTypePriority(res.SubType) {
		res.SubType = typ
	}
}

func appendUnique(dst []string, val string) []string {
	if val == "" {
		return dst
	}
	for _, x := range dst {
		if x == val {
			return dst
		}
	}
	return append(dst, val)
}
