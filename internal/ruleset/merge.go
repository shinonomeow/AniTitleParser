package ruleset

import "strings"

// Merge 将 src 叠加到 dst（src 优先）：
//   - [remove] 先从 dst 删除指定词条
//   - 词条按 (字段, 标准值) 整条替换，组合词按写法替换
//   - tagged / glued / 噪声 / 字幕组后缀等列表追加去重
//   - 集数规则按 id 替换，分隔符追加去重，字幕组规则按 name 整份替换
func Merge(dst, src *Config) {
	removeEntries(&dst.Lexicon, src.Remove)
	mergeLexicon(&dst.Lexicon, &src.Lexicon)

	dst.Noise.Exact = appendUnique(dst.Noise.Exact, src.Noise.Exact...)
	dst.Noise.Prefix = appendUnique(dst.Noise.Prefix, src.Noise.Prefix...)
	dst.Noise.Contains = appendUnique(dst.Noise.Contains, src.Noise.Contains...)
	dst.Noise.Fillers = appendUnique(dst.Noise.Fillers, src.Noise.Fillers...)
	dst.Noise.Regex = appendUnique(dst.Noise.Regex, src.Noise.Regex...)
	dst.GroupHint.Suffixes = appendUnique(dst.GroupHint.Suffixes, src.GroupHint.Suffixes...)
	dst.Patterns = mergePatterns(dst.Patterns, src.Patterns)
	dst.Separators = appendUnique(dst.Separators, src.Separators...)

	for _, g := range src.Groups {
		replaceOrAppend(&dst.Groups, g, func(x GroupProfile) bool { return strings.EqualFold(x.Name, g.Name) })
	}
}

func mergeLexicon(dst, src *Lexicon) {
	if dst.order == nil {
		dst.order = map[string][]string{}
	}
	for _, name := range fieldNames {
		d := dst.field(name)
		for _, value := range src.values(name) {
			if *d == nil {
				*d = map[string][]string{}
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
	dst.Tagged = appendUnique(dst.Tagged, src.Tagged...)
	dst.Glued = appendUnique(dst.Glued, src.Glued...)
}

// removeEntries 删除词条，连同它的写法一起从 tagged / glued 中移除
func removeEntries(lex *Lexicon, remove map[string][]string) {
	for field, values := range remove {
		for _, v := range values {
			if field == "combo" {
				delete(lex.Combo, v)
				lex.Tagged, lex.Glued = without(lex.Tagged, v), without(lex.Glued, v)
				continue
			}
			m := *lex.field(field)
			for _, form := range append([]string{v}, m[v]...) {
				lex.Tagged, lex.Glued = without(lex.Tagged, form), without(lex.Glued, form)
			}
			delete(m, v)
		}
	}
}

// mergePatterns 带 id 的模板按 id 替换（disable = true 可关闭内置模板），无 id 的追加
func mergePatterns(dst, src []PatternDef) []PatternDef {
	for _, p := range src {
		if p.ID == "" {
			dst = append(dst, p)
			continue
		}
		replaceOrAppend(&dst, p, func(x PatternDef) bool { return x.ID == p.ID })
	}
	return dst
}

// clone 深拷贝 Config（用于在通用层之上叠加特定规则）
func (c *Config) clone() *Config {
	out := &Config{}
	Merge(out, c)
	return out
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

// without 去掉列表中（大小写无关）等于 s 的项
func without(list []string, s string) []string {
	var out []string
	for _, v := range list {
		if !strings.EqualFold(v, s) {
			out = append(out, v)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}
