package ruleset

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// Ruleset 是加载完成的完整规则：通用层 + 全部条件额外规则（[[rule]]）。
// 每次解析先按括号切块，再调用 Select 根据切出的块命中额外规则并拿到合成后的 Compiled 视图。
type Ruleset struct {
	cfg   *Config
	base  *Compiled
	index map[string][]int // 小写识别词 → cfg.Rules 下标列表

	cache sync.Map // 命中规则组合 key（uint64 位掩码或逗号拼接下标）→ *Compiled
}

// New 由合并后的 Config 构建 Ruleset，并预先校验全部条件规则
func New(cfg *Config) (*Ruleset, error) {
	base, err := compile(cfg)
	if err != nil {
		return nil, err
	}
	r := &Ruleset{cfg: cfg, base: base, index: map[string][]int{}}
	for i := range cfg.Rules {
		rp := &cfg.Rules[i]
		if err := validateCompiledRule(cfg, rp); err != nil {
			label := rp.ID
			if label == "" {
				label = fmt.Sprintf("#%d", i)
			}
			return nil, fmt.Errorf("rule %s: %w", label, err)
		}
		for _, m := range rp.Match {
			key := strings.ToLower(strings.TrimSpace(m))
			if key == "" {
				continue
			}
			if !containsInt(r.index[key], i) {
				r.index[key] = append(r.index[key], i)
			}
		}
	}
	return r, nil
}

func validateCompiledRule(base *Config, rp *RuleProfile) error {
	cfg := base.cloneBase()
	applyRule(cfg, rp)
	_, err := compile(cfg)
	return err
}

// Base 返回仅包含通用层的编译视图
func (r *Ruleset) Base() *Compiled { return r.base }

// Select 根据括号切出的块列表返回适用规则：命中带条件规则的识别词时，返回叠加后的视图
func (r *Ruleset) Select(blocks []string) *Compiled {
	if len(r.cfg.Rules) == 0 || len(blocks) == 0 {
		return r.base
	}
	if len(r.cfg.Rules) <= 64 {
		return r.selectBitmask(blocks)
	}
	return r.selectLarge(blocks)
}

func (r *Ruleset) selectBitmask(blocks []string) *Compiled {
	var mask uint64
	r.forEachMatched(blocks, func(ri int) {
		mask |= 1 << uint(ri)
	})
	if mask == 0 {
		return r.base
	}
	if v, ok := r.cache.Load(mask); ok {
		return v.(*Compiled)
	}
	var matched []int
	for i := range r.cfg.Rules {
		if mask&(1<<uint(i)) != 0 {
			matched = append(matched, i)
		}
	}
	c := r.compileWithRules(matched)
	r.cache.Store(mask, c)
	return c
}

func (r *Ruleset) selectLarge(blocks []string) *Compiled {
	seen := make([]bool, len(r.cfg.Rules))
	any := false
	r.forEachMatched(blocks, func(ri int) {
		seen[ri] = true
		any = true
	})
	if !any {
		return r.base
	}
	var matched []int
	var key strings.Builder
	for i, hit := range seen {
		if !hit {
			continue
		}
		if len(matched) > 0 {
			key.WriteByte(',')
		}
		key.WriteString(strconv.Itoa(i))
		matched = append(matched, i)
	}
	k := key.String()
	if v, ok := r.cache.Load(k); ok {
		return v.(*Compiled)
	}
	c := r.compileWithRules(matched)
	r.cache.Store(k, c)
	return c
}

// forEachMatched 遍历所有块（整块及按 &/＆ 拆分后的子项），查识别词索引
func (r *Ruleset) forEachMatched(blocks []string, fn func(ri int)) {
	for _, raw := range blocks {
		for _, ri := range r.index[strings.ToLower(raw)] {
			fn(ri)
		}
		if strings.ContainsAny(raw, "&＆") {
			for _, part := range strings.FieldsFunc(raw, func(c rune) bool { return c == '&' || c == '＆' }) {
				if key := strings.ToLower(strings.TrimSpace(part)); key != "" {
					for _, ri := range r.index[key] {
						fn(ri)
					}
				}
			}
		}
	}
}

// compileWithRules 通用层 + 命中的全部条件规则（按声明顺序依次叠加）
func (r *Ruleset) compileWithRules(matched []int) *Compiled {
	cfg := r.cfg.cloneBase()
	for _, ri := range matched {
		applyRule(cfg, &r.cfg.Rules[ri])
	}
	c, err := compile(cfg)
	if err != nil {
		return r.base // New 已预校验，理论上不会发生
	}
	return c
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
