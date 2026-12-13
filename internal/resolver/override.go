package resolver

import (
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// ApplyOverrides 应用 TOML 中的 [[patch.override]] 字段覆盖补丁
func ApplyOverrides(raw string, rules *ruleset.Compiled, res *Result) {
	overrides := rules.Overrides()
	if len(overrides) == 0 {
		return
	}
	for _, ov := range overrides {
		if len(ov.When) == 0 {
			continue
		}
		matched := true
		for _, sub := range ov.When {
			if !strings.Contains(raw, sub) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		if ov.TitleZH != "" {
			res.TitleZH = ov.TitleZH
		}
		if ov.TitleJP != "" {
			res.TitleJP = ov.TitleJP
		}
		if ov.TitleEN != "" {
			res.TitleEN = ov.TitleEN
		}
		if ov.Title != "" {
			res.Title = ov.Title
		} else if ov.TitleZH != "" {
			res.Title = ov.TitleZH
		}
		if ov.Group != "" {
			res.Groups = []string{ov.Group}
		}
		if ov.Season > 0 {
			res.Season = ov.Season
		}
		if ov.Episode > 0 {
			res.Episode = ov.Episode
			res.Collection = false
		}
		if ov.Resolution != "" {
			res.Resolution = ov.Resolution
		}
		if ov.Source != "" {
			res.Source = ov.Source
		}
	}
}
