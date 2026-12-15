package ruleset

import "strings"

// Merge 将 src 叠加到 dst（src 优先）：
//   - [remove] 先从 dst 删除指定词条
//   - 词条按 (字段, 标准值) 整条替换，组合词按写法替换
//   - 噪声 / 字幕组后缀 / 分隔符等列表追加去重
//   - 集数规则按 id 替换，已知字幕组按 name 替换，条件规则按 id 替换（无 id 追加）
func Merge(dst, src *Config) {
	mergeRuleSpec(&dst.RuleSpec, &src.RuleSpec, false)
	dst.GroupHint.Suffixes = appendUnique(dst.GroupHint.Suffixes, src.GroupHint.Suffixes...)

	for _, g := range src.Groups {
		replaceOrAppend(&dst.Groups, g, func(x GroupDef) bool { return strings.EqualFold(x.Name, g.Name) })
	}
	for _, rp := range src.Rules {
		if rp.ID == "" {
			dst.Rules = append(dst.Rules, rp)
			continue
		}
		replaceOrAppend(&dst.Rules, rp, func(x RuleProfile) bool { return x.ID == rp.ID })
	}
}

// applyRule 将命中的条件规则叠加到通用层副本之上（新增集数规则排在通用规则之前）
func applyRule(dst *Config, rp *RuleProfile) {
	mergeRuleSpec(&dst.RuleSpec, &rp.RuleSpec, true)
}

func mergeRuleSpec(dst, src *RuleSpec, prependNewPatterns bool) {
	removeEntries(&dst.Lexicon, src.Remove)
	mergeLexicon(&dst.Lexicon, &src.Lexicon)

	dst.Noise.Block.Exact = appendUnique(dst.Noise.Block.Exact, src.Noise.Block.Exact...)
	dst.Noise.Block.Prefix = appendUnique(dst.Noise.Block.Prefix, src.Noise.Block.Prefix...)
	dst.Noise.Block.Contains = appendUnique(dst.Noise.Block.Contains, src.Noise.Block.Contains...)
	dst.Noise.Extract.Regex = appendUnique(dst.Noise.Extract.Regex, src.Noise.Extract.Regex...)
	dst.Noise.Extract.Words = appendUnique(dst.Noise.Extract.Words, src.Noise.Extract.Words...)
	dst.Noise.Weak.Words = appendUnique(dst.Noise.Weak.Words, src.Noise.Weak.Words...)
	dst.Patterns = mergePatterns(dst.Patterns, src.Patterns, prependNewPatterns)
	dst.Separators = appendUnique(dst.Separators, src.Separators...)
}

func mergeLexicon(dst, src *Lexicon) {
	if dst.order == nil {
		dst.order = map[string][]string{}
	}
	for _, name := range fieldNames {
		d := dst.field(name)
		for _, value := range src.values(name) {
			if *d == nil {
				*d = map[string]EntryForms{}
			}
			if _, exists := (*d)[value]; !exists {
				dst.order[name] = append(dst.order[name], value)
			}
			(*d)[value] = (*src.field(name))[value]
		}
	}
	for form, values := range src.Combo {
		if dst.Combo == nil {
			dst.Combo = map[string]map[string][]string{}
		}
		dst.Combo[form] = values
	}
}

// removeEntries 删除词条
func removeEntries(lex *Lexicon, remove map[string][]string) {
	for field, values := range remove {
		for _, v := range values {
			if field == "combo" {
				delete(lex.Combo, v)
				continue
			}
			delete(*lex.field(field), v)
		}
	}
}

// mergePatterns 带 id 的模板按 id 替换（disable = true 可关闭内置模板）；
// 新增模板在 prependNew=true 时插到前面（条件规则优先于通用规则），否则追加到末尾。
func mergePatterns(dst, src []PatternDef, prependNew bool) []PatternDef {
	var prepended []PatternDef
	for _, p := range src {
		if p.ID != "" {
			if replaceExisting(dst, p, func(x PatternDef) bool { return x.ID == p.ID }) {
				continue
			}
		}
		if prependNew {
			prepended = append(prepended, p)
		} else {
			dst = append(dst, p)
		}
	}
	if len(prepended) > 0 {
		dst = append(prepended, dst...)
	}
	return dst
}

// cloneBase 深拷贝基础层（不含条件规则列表），用于叠加命中的条件规则
func (c *Config) cloneBase() *Config {
	out := &Config{}
	mergeRuleSpec(&out.RuleSpec, &c.RuleSpec, false)
	out.GroupHint.Suffixes = appendUnique(out.GroupHint.Suffixes, c.GroupHint.Suffixes...)
	out.Groups = append(out.Groups, c.Groups...)
	return out
}

func replaceExisting[T any](list []T, item T, same func(T) bool) bool {
	for i := range list {
		if same(list[i]) {
			list[i] = item
			return true
		}
	}
	return false
}

func replaceOrAppend[T any](list *[]T, item T, same func(T) bool) {
	for i := range *list {
		if same((*list)[i]) {
			(*list)[i] = item
			return
		}
	}
	*list = append(*list, item)
}

func appendUnique(dst []string, src ...string) []string {
	for _, s := range src {
		if s != "" && !containsFold(dst, s) {
			dst = append(dst, s)
		}
	}
	return dst
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}
