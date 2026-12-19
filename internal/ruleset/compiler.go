package ruleset

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Compiled 是编译后的只读规则视图（并发安全）
type Compiled struct {
	dict            map[string]DictEntry
	groups          map[string]string
	groupSuffixes   []string
	noiseBlocks     map[string]bool
	noisePrefixes   []string
	noiseContains   []string
	noiseRegex      []*regexp.Regexp
	noisePrefixRe   []*regexp.Regexp
	exactPatterns   []*Pattern
	exactWords      []string // 精确（非 StrictContext）词条，小写、按字节长度降序
	subLangOrder    map[string]int
	subTypePriority map[string]int
	patterns        []*Pattern
	separators      []string // 按长度降序
}

func compile(cfg *Config) (*Compiled, error) {
	// 跨类优先级固定为 collection → episode → season → version → date → year
	var patterns []*Pattern
	for _, group := range []struct {
		kind TokenKind
		defs []PatternDef
	}{
		{KindCollection, cfg.Collection},
		{KindEpisode, cfg.Episode},
		{KindSeason, cfg.Season},
		{KindVersion, cfg.Version},
		{KindDate, cfg.Date},
		{KindYear, cfg.Year},
	} {
		ps, err := compilePatterns(group.kind, group.defs)
		if err != nil {
			return nil, err
		}
		patterns = append(patterns, ps...)
	}

	c := &Compiled{
		patterns:        patterns,
		dict:            make(map[string]DictEntry),
		groups:          make(map[string]string),
		groupSuffixes:   lowerAll(cfg.GroupHint.Suffixes),
		noiseBlocks:     make(map[string]bool),
		noisePrefixes:   lowerAll(cfg.Noise.Block.Prefix),
		noiseContains:   lowerAll(cfg.Noise.Block.Contains),
		subLangOrder:    make(map[string]int),
		subTypePriority: make(map[string]int),
	}

	lex := &cfg.Lexicon

	// 1. 字段词表：默认 weak，仅显式标记 exact 的写法参与粘连切词
	for _, name := range fieldNames {
		kind := fieldKinds[name]
		values := lex.values(name)
		for i, value := range values {
			forms := (*lex.field(name))[value]
			exactEntry := DictEntry{Kind: kind, Values: []Value{{Kind: kind, Norm: value}}}
			weakEntry := DictEntry{Kind: kind, Values: exactEntry.Values, StrictContext: true}
			if forms.hasExact(value) {
				c.addForm(value, exactEntry)
			} else {
				c.addForm(value, weakEntry)
			}
			for _, f := range forms.Weak {
				c.addForm(f, weakEntry)
			}
			for _, f := range forms.Exact {
				c.addForm(f, exactEntry)
			}
			switch kind {
			case KindSubLang:
				c.subLangOrder[value] = i + 1
			case KindSubType:
				c.subTypePriority[value] = len(values) - i
			}
		}
	}

	// 2. 组合词（默认 exact）
	for _, form := range sortedKeysExcept(lex.Combo, nil) {
		var values []Value
		for _, field := range sortedKeysExcept(lex.Combo[form], nil) {
			kind, ok := fieldKinds[field]
			if !ok {
				return nil, fmt.Errorf("combo.%s: unknown field %q", form, field)
			}
			for _, norm := range lex.Combo[form][field] {
				values = append(values, Value{Kind: kind, Norm: norm})
			}
		}
		c.addForm(form, DictEntry{Kind: primaryKind(values), Values: values})
	}

	// 3. 噪声与精确提取正则
	for _, n := range cfg.Noise.Block.Exact {
		c.noiseBlocks[strings.ToLower(n)] = true
	}
	for _, src := range cfg.Noise.Exact.Regex {
		fullRe, err := regexp.Compile(`^(?i:` + src + `)$`)
		if err != nil {
			return nil, fmt.Errorf("noise.exact.regex %q: %w", src, err)
		}
		prefixRe, err := regexp.Compile(`^(?i:` + src + `)`)
		if err != nil {
			return nil, fmt.Errorf("noise.exact.regex %q: %w", src, err)
		}
		c.noiseRegex = append(c.noiseRegex, fullRe)
		c.noisePrefixRe = append(c.noisePrefixRe, prefixRe)
	}
	for _, n := range cfg.Noise.Exact.Words {
		c.addForm(n, DictEntry{Kind: KindNoise})
	}
	for _, n := range cfg.Noise.Weak.Words {
		c.addForm(n, DictEntry{Kind: KindNoise, StrictContext: true})
	}
	for _, p := range c.patterns {
		if p.Exact {
			c.exactPatterns = append(c.exactPatterns, p)
		}
	}

	// 4. 已知字幕组
	for _, g := range cfg.Groups {
		c.groups[strings.ToLower(g.Name)] = g.Name
		for _, f := range g.Forms {
			c.groups[strings.ToLower(f)] = g.Name
		}
	}

	// 5. 精确切词表（按长度降序）
	for form, entry := range c.dict {
		if !entry.StrictContext {
			c.exactWords = append(c.exactWords, form)
		}
	}
	sortLongerFirst(c.exactWords)

	// 6. 分隔符（按长度降序）
	c.separators = appendUnique(nil, cfg.Separators...)
	sortLongerFirst(c.separators)
	return c, nil
}

func (c *Compiled) addForm(form string, de DictEntry) {
	if form != "" {
		c.dict[strings.ToLower(form)] = de
	}
}

func primaryKind(vals []Value) TokenKind {
	for _, v := range vals {
		if v.Kind == KindSubLang {
			return KindSubLang
		}
	}
	if len(vals) > 0 {
		return vals[0].Kind
	}
	return KindUnknown
}

func sortLongerFirst(list []string) {
	sort.Slice(list, func(i, j int) bool {
		if len(list[i]) != len(list[j]) {
			return len(list[i]) > len(list[j])
		}
		return list[i] < list[j]
	})
}

func lowerAll(list []string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = strings.ToLower(s)
	}
	return out
}

// --- 查询方法 ---

func (c *Compiled) Patterns() []*Pattern              { return c.patterns }
func (c *Compiled) ExactPatterns() []*Pattern         { return c.exactPatterns }
func (c *Compiled) ExactNoiseRegex() []*regexp.Regexp { return c.noisePrefixRe }
func (c *Compiled) ExactWords() []string              { return c.exactWords }
func (c *Compiled) Separators() []string              { return c.separators }

func (c *Compiled) LookupDict(s string) (DictEntry, bool) {
	e, ok := c.dict[strings.ToLower(s)]
	return e, ok
}

func (c *Compiled) LookupGroup(s string) (string, bool) {
	name, ok := c.groups[strings.ToLower(s)]
	return name, ok
}

func (c *Compiled) HasGroupSuffix(s string) bool {
	low := strings.ToLower(s)
	for _, suf := range c.groupSuffixes {
		if len(low) > len(suf) && strings.HasSuffix(low, suf) {
			return true
		}
	}
	return false
}

func (c *Compiled) IsNoiseBlock(raw string) bool {
	low := strings.ToLower(raw)
	if c.noiseBlocks[low] {
		return true
	}
	for _, pre := range c.noisePrefixes {
		if strings.HasPrefix(low, pre) {
			return true
		}
	}
	for _, sub := range c.noiseContains {
		if strings.Contains(low, sub) {
			return true
		}
	}
	return c.IsNoiseText(raw)
}

func (c *Compiled) IsNoiseText(s string) bool {
	for _, re := range c.noiseRegex {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

func (c *Compiled) SubLangOrder(lang string) int {
	if ord, ok := c.subLangOrder[lang]; ok {
		return ord
	}
	return len(c.subLangOrder) + 1
}

func (c *Compiled) SubTypePriority(typ string) int {
	if p, ok := c.subTypePriority[typ]; ok {
		return p
	}
	return 1
}
