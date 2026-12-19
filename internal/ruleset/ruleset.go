package ruleset

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// CompiledReplace 编译后的单条替换规则
type CompiledReplace struct {
	from string
	re   *regexp.Regexp
	to   string
}

func (r CompiledReplace) apply(s string) string {
	if r.re != nil {
		return r.re.ReplaceAllString(s, r.to)
	}
	return strings.ReplaceAll(s, r.from, r.to)
}

// MatchedRule 一条命中的条件自定义规则
type MatchedRule struct {
	index      int
	hasOverlay bool
	replaces   []CompiledReplace
	Set        SetSpec
}

type compiledRule struct {
	index         int
	matchTerms    map[string]bool
	containsTerms []string
	re            *regexp.Regexp
	hasOverlay    bool
	replaces      []CompiledReplace
	set           SetSpec
}

// Ruleset 是加载完成的完整规则：通用层 + 条件自定义规则（[[rule]]）
type Ruleset struct {
	cfg   *Config
	base  *Compiled
	rules []compiledRule
	cache sync.Map // 叠加规则下标组合 key → *Compiled
}

// New 由合并后的 Config 构建 Ruleset，并预先编译与校验全部条件规则
func New(cfg *Config) (*Ruleset, error) {
	base, err := compile(cfg)
	if err != nil {
		return nil, err
	}
	r := &Ruleset{
		cfg:   cfg,
		base:  base,
		rules: make([]compiledRule, len(cfg.Rules)),
	}
	for i := range cfg.Rules {
		rp := &cfg.Rules[i]
		cr, err := compileRule(cfg, i, rp)
		if err != nil {
			label := rp.ID
			if label == "" {
				label = fmt.Sprintf("#%d", i)
			}
			return nil, fmt.Errorf("rule %s: %w", label, err)
		}
		r.rules[i] = cr
	}
	return r, nil
}

func compileRule(base *Config, idx int, rp *RuleProfile) (compiledRule, error) {
	cr := compiledRule{
		index:      idx,
		hasOverlay: !rp.RuleSpec.isEmpty(),
		set:        rp.Set,
	}
	if cr.hasOverlay {
		cfg := base.cloneBase()
		applyRule(cfg, rp)
		if _, err := compile(cfg); err != nil {
			return cr, err
		}
	}
	if len(rp.Match) > 0 {
		cr.matchTerms = make(map[string]bool, len(rp.Match))
		for _, m := range rp.Match {
			if k := strings.ToLower(strings.TrimSpace(m)); k != "" {
				cr.matchTerms[k] = true
			}
		}
	}
	for _, c := range rp.Contains {
		if k := strings.ToLower(strings.TrimSpace(c)); k != "" {
			cr.containsTerms = append(cr.containsTerms, k)
		}
	}
	if strings.TrimSpace(rp.Regex) != "" {
		re, err := regexp.Compile(`(?i:` + rp.Regex + `)`)
		if err != nil {
			return cr, err
		}
		cr.re = re
	}
	for _, rep := range rp.Replace {
		if rep.Regex != "" {
			re, err := regexp.Compile(`(?i:` + rep.Regex + `)`)
			if err != nil {
				return cr, err
			}
			cr.replaces = append(cr.replaces, CompiledReplace{re: re, to: rep.To})
		} else {
			cr.replaces = append(cr.replaces, CompiledReplace{from: rep.From, to: rep.To})
		}
	}
	return cr, nil
}

// Base 返回仅包含通用层的编译视图
func (r *Ruleset) Base() *Compiled { return r.base }

// Select 仅按括号切块列表选择叠加后的规则视图（兼容纯块级查询）
func (r *Ruleset) Select(blocks []string) *Compiled {
	c, _ := r.Match("", blocks)
	return c
}

// Match 根据标题文本与括号块列表匹配所有满足条件的 [[rule]]，返回合成后的规则视图与命中规则列表
func (r *Ruleset) Match(text string, blocks []string) (*Compiled, []MatchedRule) {
	if len(r.rules) == 0 {
		return r.base, nil
	}

	var (
		blockSet   map[string]bool
		lowerReady bool
		textLower  string
		matched    []MatchedRule
		overlays   []int
	)

	ensureBlocks := func() map[string]bool {
		if blockSet != nil {
			return blockSet
		}
		blockSet = make(map[string]bool, len(blocks)*2)
		for _, raw := range blocks {
			blockSet[strings.ToLower(raw)] = true
			if strings.ContainsAny(raw, "&＆") {
				for _, part := range strings.FieldsFunc(raw, func(c rune) bool { return c == '&' || c == '＆' }) {
					if k := strings.ToLower(strings.TrimSpace(part)); k != "" {
						blockSet[k] = true
					}
				}
			}
		}
		return blockSet
	}

	ensureLower := func() string {
		if !lowerReady {
			textLower = strings.ToLower(text)
			lowerReady = true
		}
		return textLower
	}

	for i := range r.rules {
		cr := &r.rules[i]
		if len(cr.matchTerms) > 0 && !matchesAnyBlock(cr.matchTerms, ensureBlocks()) {
			continue
		}
		if len(cr.containsTerms) > 0 && !matchesAnySubstring(cr.containsTerms, ensureLower()) {
			continue
		}
		if cr.re != nil && !cr.re.MatchString(text) {
			continue
		}
		matched = append(matched, MatchedRule{
			index:      cr.index,
			hasOverlay: cr.hasOverlay,
			replaces:   cr.replaces,
			Set:        cr.set,
		})
		if cr.hasOverlay {
			overlays = append(overlays, cr.index)
		}
	}

	if len(overlays) == 0 {
		return r.base, matched
	}
	return r.overlayCompiled(overlays), matched
}

// ApplyReplaces 按命中顺序执行所有命中规则中的 replace 文本替换
func ApplyReplaces(s string, matched []MatchedRule) (string, bool) {
	orig := s
	for _, mr := range matched {
		for _, rep := range mr.replaces {
			s = rep.apply(s)
		}
	}
	return s, s != orig
}

func (r *Ruleset) overlayCompiled(indices []int) *Compiled {
	key := overlayKey(indices)
	if v, ok := r.cache.Load(key); ok {
		return v.(*Compiled)
	}
	cfg := r.cfg.cloneBase()
	for _, ri := range indices {
		applyRule(cfg, &r.cfg.Rules[ri])
	}
	c, err := compile(cfg)
	if err != nil {
		return r.base
	}
	r.cache.Store(key, c)
	return c
}

func overlayKey(indices []int) any {
	if len(indices) > 0 && indices[len(indices)-1] < 64 {
		var mask uint64
		for _, ri := range indices {
			mask |= 1 << uint(ri)
		}
		return mask
	}
	var b strings.Builder
	for i, ri := range indices {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(ri))
	}
	return b.String()
}

func matchesAnyBlock(terms, blocks map[string]bool) bool {
	for t := range terms {
		if blocks[t] {
			return true
		}
	}
	return false
}

func matchesAnySubstring(terms []string, textLower string) bool {
	for _, t := range terms {
		if strings.Contains(textLower, t) {
			return true
		}
	}
	return false
}
