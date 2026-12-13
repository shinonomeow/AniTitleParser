package ruleset

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Compiled 是编译后的只读规则集（并发安全，可跨协程共享）
type Compiled struct {
	dict            map[string]DictEntry
	groups          map[string]string
	groupSuffixes   []string
	noiseBlocks     map[string]bool
	noisePrefixes   []string
	noiseContains   []string
	compoundPieces  []CompoundPiece
	protect         []string
	protectByFirst  [256][]string
	rewriter        *strings.Replacer
	overrides       []OverridePatch
	subLangOrder    map[string]int
	subTypePriority map[string]int
}

// Compile 将合并后的 Config 编译为只读高频查询结构
func Compile(cfg *Config) *Compiled {
	c := &Compiled{
		dict:          make(map[string]DictEntry, 180),
		groups:        make(map[string]string, len(cfg.Group.Values)),
		groupSuffixes: append([]string(nil), cfg.Group.Suffixes...),
		noiseBlocks:   make(map[string]bool, len(cfg.Noise.Exact)),
		noisePrefixes: append([]string(nil), cfg.Noise.Prefixes...),
		noiseContains: append([]string(nil), cfg.Noise.Contains...),
		overrides:     append([]OverridePatch(nil), cfg.Patch.Override...),
	}

	addSet := func(set *ValueAliasSet, kind TokenKind) {
		for _, v := range set.Values {
			if v != "" {
				c.dict[strings.ToLower(v)] = DictEntry{Kind: kind, Norms: []string{v}}
			}
		}
		for alias, norm := range set.Aliases {
			if alias != "" {
				c.dict[strings.ToLower(alias)] = DictEntry{Kind: kind, Norms: []string{norm}}
			}
		}
		for key, norms := range set.Expand {
			if len(norms) == 0 {
				continue
			}
			cp := append([]string(nil), norms...)
			c.dict[strings.ToLower(key)] = DictEntry{Kind: kind, Norms: cp}
		}
	}

	addSet(&cfg.Media.Resolution, KindResolution)
	addSet(&cfg.Media.Source, KindSource)
	addSet(&cfg.Media.Video, KindVideo)
	addSet(&cfg.Media.Audio, KindAudio)
	addSet(&cfg.Media.Container, KindContainer)
	addSet(&cfg.Tag, KindTag)

	// 字幕语言与类型
	for alias, lang := range cfg.Media.Subtitle.Langs {
		if alias != "" {
			c.dict[strings.ToLower(alias)] = DictEntry{Kind: KindSubLang, Norms: []string{lang}}
		}
	}
	for key, langs := range cfg.Media.Subtitle.Expand {
		if len(langs) == 0 {
			continue
		}
		cp := append([]string(nil), langs...)
		c.dict[strings.ToLower(key)] = DictEntry{Kind: KindSubLang, Norms: cp}
	}
	for _, t := range cfg.Media.Subtitle.Types {
		if t != "" {
			c.dict[strings.ToLower(t)] = DictEntry{Kind: KindSubType, Norms: []string{t}}
		}
	}
	for alias, typ := range cfg.Media.Subtitle.Aliases {
		if alias != "" {
			c.dict[strings.ToLower(alias)] = DictEntry{Kind: KindSubType, Norms: []string{typ}}
		}
	}

	// 编译中文/混合连写复合标签词表（按长度降序排列）
	c.compileCompoundPieces(cfg)

	// 噪声词
	for _, n := range cfg.Noise.Exact {
		if n != "" {
			low := strings.ToLower(n)
			c.dict[low] = DictEntry{Kind: KindNoise}
			c.noiseBlocks[low] = true
		}
	}

	// 统一应用 [context] strict 标记
	for _, w := range cfg.Context.Strict {
		low := strings.ToLower(w)
		if e, ok := c.dict[low]; ok {
			e.StrictContext = true
			c.dict[low] = e
		}
	}

	// 字幕组表
	for _, g := range cfg.Group.Values {
		if g != "" {
			c.groups[strings.ToLower(g)] = g
		}
	}

	// keep 原子保护短语去重、按长度降序，并按首字节建索引
	seen := make(map[string]bool, len(cfg.Patch.Keep))
	for _, ph := range cfg.Patch.Keep {
		if ph != "" && !seen[ph] {
			seen[ph] = true
			c.protect = append(c.protect, ph)
		}
	}
	sort.Slice(c.protect, func(i, j int) bool {
		if len(c.protect[i]) != len(c.protect[j]) {
			return len(c.protect[i]) > len(c.protect[j])
		}
		return c.protect[i] < c.protect[j]
	})
	for _, ph := range c.protect {
		b := ph[0]
		c.protectByFirst[b] = append(c.protectByFirst[b], ph)
	}

	// replace 预处理补丁编译为单个 strings.Replacer
	if len(cfg.Patch.Replace) > 0 {
		pairs := make([]string, 0, len(cfg.Patch.Replace)*2)
		for _, rw := range cfg.Patch.Replace {
			if rw.From != "" {
				pairs = append(pairs, rw.From, rw.To)
			}
		}
		if len(pairs) > 0 {
			c.rewriter = strings.NewReplacer(pairs...)
		}
	}

	// 字幕语言排序（默认 简/繁/日/英）
	langOrder := cfg.Media.Subtitle.LangOrder
	if len(langOrder) == 0 {
		langOrder = []string{"简", "繁", "日", "英"}
	}
	c.subLangOrder = make(map[string]int, len(langOrder))
	for i, l := range langOrder {
		c.subLangOrder[l] = i + 1
	}

	// 字幕类型优先级（默认 内封/外挂/内嵌/硬字幕/软字幕=3, ASS/SRT/PGS=2, 其余=1）
	c.subTypePriority = map[string]int{
		"内封": 3, "外挂": 3, "内嵌": 3, "硬字幕": 3, "软字幕": 3,
		"ASS": 2, "SRT": 2, "PGS": 2,
	}
	for k, v := range cfg.Media.Subtitle.TypePriority {
		c.subTypePriority[k] = v
	}

	return c
}

func (c *Compiled) compileCompoundPieces(cfg *Config) {
	seenPiece := make(map[string]bool, 64)
	addPiece := func(text string, kind TokenKind, norm string) {
		if text == "" {
			return
		}
		isASCII := true
		for i := 0; i < len(text); i++ {
			if text[i] >= utf8.RuneSelf {
				isASCII = false
				break
			}
		}
		key := text
		if isASCII {
			key = strings.ToLower(text)
		}
		if seenPiece[key] {
			return
		}
		seenPiece[key] = true
		c.compoundPieces = append(c.compoundPieces, CompoundPiece{
			Text:      key,
			Kind:      kind,
			Norm:      norm,
			ASCIIFold: isASCII,
		})
	}

	for k, lang := range cfg.Media.Subtitle.Langs {
		if len(k) > 0 && k[0] >= utf8.RuneSelf {
			addPiece(k, KindSubLang, lang)
		}
	}
	for _, typ := range cfg.Media.Subtitle.Types {
		addPiece(typ, KindSubType, typ)
	}
	for alias, typ := range cfg.Media.Subtitle.Aliases {
		addPiece(alias, KindSubType, typ)
	}
	for _, filler := range cfg.Media.Subtitle.Fillers {
		addPiece(filler, KindNoise, "")
	}
	for _, cont := range cfg.Media.Container.Values {
		if len(cont) >= 3 {
			addPiece(cont, KindContainer, cont)
		}
	}
	// 将 3 字节以上来源名（如 TVB / ViuTV）与多字中文标签（如 粤语 / 无修版）纳入复合切片，
	// 使 [TVB粤语]、[ViuTV粤语] 等连写标签可被通用解析，无需 replace 补丁。
	for _, src := range cfg.Media.Source.Values {
		if len(src) >= 3 {
			addPiece(src, KindSource, src)
		}
	}
	for _, tag := range cfg.Tag.Values {
		if len(tag) >= 6 && tag[0] >= utf8.RuneSelf { // 至少 2 个汉字
			addPiece(tag, KindTag, tag)
		}
	}

	sort.Slice(c.compoundPieces, func(i, j int) bool {
		if len(c.compoundPieces[i].Text) != len(c.compoundPieces[j].Text) {
			return len(c.compoundPieces[i].Text) > len(c.compoundPieces[j].Text)
		}
		return c.compoundPieces[i].Text < c.compoundPieces[j].Text
	})
}
