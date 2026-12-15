package ruleset

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Compiled 是编译后的只读规则视图（并发安全）。
// 一个 Compiled = 通用层 [+ 某个字幕组规则] 合成后的结果；
// 下游标注器只看 Compiled，不关心规则来自哪一层。
type Compiled struct {
	dict            map[string]DictEntry
	groups          map[string]string
	groupSuffixes   []string
	noiseBlocks     map[string]bool
	noisePrefixes   []string
	noiseContains   []string
	noiseRegex      []*regexp.Regexp
	extractRegex    []*regexp.Regexp // 分词阶段可精确提取的正则（noise.extract.regex + pattern.extract），前缀锚定 ^(?i:...)
	exactWords      []string         // 所有精确（非 StrictContext）词条，小写、按长度降序
	subLangOrder    map[string]int
	subTypePriority map[string]int
	patterns        []*Pattern
	separators      []string // 长的优先
}

// compile 将合并后的 Config 编译为只读查询结构
func compile(cfg *Config) (*Compiled, error) {
	patterns, err := compilePatterns(cfg.Patterns)
	if err != nil {
		return nil, err
	}
	c := &Compiled{
		patterns:        patterns,
		dict:            make(map[string]DictEntry),
		groups:          make(map[string]string),
		groupSuffixes:   lowerAll(cfg.GroupHint.Suffixes),
		noiseBlocks:     make(map[string]bool),
		noisePrefixes:   cfg.Noise.Block.Prefix,
		noiseContains:   cfg.Noise.Block.Contains,
		subLangOrder:    make(map[string]int),
		subTypePriority: make(map[string]int),
	}

	lex := &cfg.Lexicon

	// 1. 字段词表：每个词条自带 exact（确定）与 weak（不确定）写法
	for _, name := range fieldNames {
		kind := fieldKinds[name]
		values := lex.values(name)
		for i, value := range values {
			forms := (*lex.field(name))[value]
			exactEntry := DictEntry{Kind: kind, Values: []Value{{Kind: kind, Norm: value}}}
			weakEntry := DictEntry{Kind: kind, Values: exactEntry.Values, StrictContext: true}
			if !forms.hasWeak(value) {
				c.addForm(value, exactEntry)
			}
			for _, f := range forms.Exact {
				c.addForm(f, exactEntry)
			}
			for _, f := range forms.Weak {
				c.addForm(f, weakEntry)
			}
			switch kind {
			case KindSubLang:
				c.subLangOrder[value] = i + 1 // 越靠前排序越前
			case KindSubType:
				c.subTypePriority[value] = len(values) - i // 越靠前优先级越高
			}
		}
	}

	// 2. 组合词
	for _, form := range sortedKeysExcept(lex.Combo, nil) {
		var values []Value
		for _, field := range sortedKeysExcept(lex.Combo[form], nil) {
			kind, ok := fieldKinds[field]
			if !ok {
				return nil, fmt.Errorf("lexicon.combo.%s: unknown field %q", form, field)
			}
			for _, norm := range lex.Combo[form][field] {
				values = append(values, Value{Kind: kind, Norm: norm})
			}
		}
		c.addForm(form, DictEntry{Kind: primaryKind(values), Values: values})
	}

	// 3. 噪声（按整块 / 可提取 / 弱词三层编译）与可提取正则
	for _, n := range cfg.Noise.Block.Exact {
		c.noiseBlocks[strings.ToLower(n)] = true
	}
	for _, src := range cfg.Noise.Extract.Regex {
		fullRe, err := regexp.Compile(`^(?i:` + src + `)$`)
		if err != nil {
			return nil, fmt.Errorf("noise.extract.regex %q: %w", src, err)
		}
		prefixRe, err := regexp.Compile(`^(?i:` + src + `)`)
		if err != nil {
			return nil, fmt.Errorf("noise.extract.regex %q: %w", src, err)
		}
		c.noiseRegex = append(c.noiseRegex, fullRe)
		c.extractRegex = append(c.extractRegex, prefixRe)
	}
	for _, n := range cfg.Noise.Extract.Words {
		c.addForm(n, DictEntry{Kind: KindNoise})
	}
	for _, n := range cfg.Noise.Weak.Words {
		c.addForm(n, DictEntry{Kind: KindNoise, StrictContext: true})
	}
	for _, p := range c.patterns {
		if !p.Extract {
			continue
		}
		prefixRe, err := regexp.Compile(`^(?i:` + p.Source + `)`)
		if err != nil {
			return nil, fmt.Errorf("pattern %q extract regex: %w", p.ID, err)
		}
		c.extractRegex = append(c.extractRegex, prefixRe)
	}

	// 4. 已知字幕组（规范名 + 写法）
	for _, g := range cfg.Groups {
		c.groups[strings.ToLower(g.Name)] = g.Name
		for _, f := range g.Forms {
			c.groups[strings.ToLower(f)] = g.Name
		}
	}

	// 5. 精确切词表（非 StrictContext 词条，长的优先）
	for form, entry := range c.dict {
		if !entry.StrictContext {
			c.exactWords = append(c.exactWords, form)
		}
	}
	sortLongerFirst(c.exactWords)

	// 6. 分隔符：长的优先
	c.separators = appendUnique(nil, cfg.Separators...)
	sortLongerFirst(c.separators)
	return c, nil
}

// Patterns 集数规则（字幕组专属在前，通用在后）
func (c *Compiled) Patterns() []*Pattern { return c.patterns }

// Separators 分隔符（长的优先）
func (c *Compiled) Separators() []string { return c.separators }

func (c *Compiled) addForm(form string, de DictEntry) {
	if form == "" {
		return
	}
	c.dict[strings.ToLower(form)] = de
}

// primaryKind 组合词的主字段：优先字幕语言（与连写标注保持一致），否则取第一个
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
	sort.Slice(list, func(i, j int) bool { return longerFirst(list[i], list[j]) })
}

// longerFirst 排序规则：长度降序，等长按字典序（保证结果确定）
func longerFirst(a, b string) bool {
	if len(a) != len(b) {
		return len(a) > len(b)
	}
	return a < b
}

func lowerAll(list []string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = strings.ToLower(s)
	}
	return out
}
