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
	compoundPieces  []CompoundPiece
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
		noisePrefixes:   cfg.Noise.Prefix,
		noiseContains:   cfg.Noise.Contains,
		subLangOrder:    make(map[string]int),
		subTypePriority: make(map[string]int),
	}

	lex := &cfg.Lexicon

	// 1. 字段词表：标准值和每个写法都指向同一个词条
	for _, name := range fieldNames {
		kind := fieldKinds[name]
		values := lex.values(name)
		for i, value := range values {
			entry := DictEntry{Kind: kind, Values: []Value{{Kind: kind, Norm: value}}}
			c.addForm(value, entry)
			for _, form := range (*lex.field(name))[value] {
				c.addForm(form, entry)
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

	// 3. 噪声词与噪声正则
	for _, src := range cfg.Noise.Regex {
		re, err := regexp.Compile(`^(?i:` + src + `)$`)
		if err != nil {
			return nil, fmt.Errorf("noise.regex %q: %w", src, err)
		}
		c.noiseRegex = append(c.noiseRegex, re)
	}
	for _, n := range cfg.Noise.Exact {
		c.addForm(n, DictEntry{Kind: KindNoise})
		c.noiseBlocks[strings.ToLower(n)] = true
	}

	// 4. tagged：给已有词条加上"只在括号内或锚点之后生效"的限制
	for _, w := range lex.Tagged {
		e, ok := c.dict[strings.ToLower(w)]
		if !ok {
			return nil, fmt.Errorf("lexicon.tagged: %q is not in the lexicon", w)
		}
		e.StrictContext = true
		c.dict[strings.ToLower(w)] = e
	}

	// 5. 已知字幕组（规范名 + 写法）
	for _, g := range cfg.Groups {
		c.groups[strings.ToLower(g.Name)] = g.Name
		for _, f := range g.Forms {
			c.groups[strings.ToLower(f)] = g.Name
		}
	}

	if err := c.compileGlued(lex.Glued, cfg.Noise.Fillers); err != nil {
		return nil, err
	}

	// 6. 分隔符：长的优先
	c.separators = appendUnique(nil, cfg.Separators...)
	sort.Slice(c.separators, func(i, j int) bool { return longerFirst(c.separators[i], c.separators[j]) })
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

// compileGlued 连写切片表：glued 清单里的词（必须已在词表中）加上噪声填充字，长的优先
func (c *Compiled) compileGlued(glued, fillers []string) error {
	for _, w := range glued {
		e, ok := c.dict[strings.ToLower(w)]
		if !ok || len(e.Values) != 1 {
			return fmt.Errorf("lexicon.glued: %q must be a single-value word in the lexicon", w)
		}
		c.compoundPieces = append(c.compoundPieces, CompoundPiece{Text: strings.ToLower(w), Kind: e.Kind, Norm: e.Values[0].Norm})
	}
	for _, f := range fillers {
		c.compoundPieces = append(c.compoundPieces, CompoundPiece{Text: strings.ToLower(f), Kind: KindNoise})
	}
	// 长的优先，保证 "简繁日" 先于 "简" 被尝试
	sort.Slice(c.compoundPieces, func(i, j int) bool {
		return longerFirst(c.compoundPieces[i].Text, c.compoundPieces[j].Text)
	})
	return nil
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
