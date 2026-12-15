package ruleset

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"
)

// Ruleset 是加载完成的完整规则：通用层 + 全部字幕组规则。
// 每次解析前调用 Select，根据标题里的字幕组拿到合成后的 Compiled 视图。
type Ruleset struct {
	cfg        *Config
	base       *Compiled
	groupIndex map[string]int // 小写写法 → cfg.Groups 下标

	cache sync.Map // 字幕组下标 → *Compiled：叠加了该组规则的视图，首次用到时编译
}

// New 由合并后的 Config 构建 Ruleset，并预先校验全部字幕组规则
func New(cfg *Config) (*Ruleset, error) {
	base, err := compile(cfg)
	if err != nil {
		return nil, err
	}
	r := &Ruleset{cfg: cfg, base: base, groupIndex: map[string]int{}}
	for i, g := range cfg.Groups {
		r.groupIndex[strings.ToLower(g.Name)] = i
		for _, f := range g.Forms {
			r.groupIndex[strings.ToLower(f)] = i
		}
		if _, err := compilePatterns(g.Patterns); err != nil {
			return nil, fmt.Errorf("group %q: %w", g.Name, err)
		}
	}
	return r, nil
}

// Select 返回本条标题适用的规则：识别出带自定义规则的字幕组时，返回叠加后的视图
func (r *Ruleset) Select(s string) *Compiled {
	gi := r.matchGroup(s)
	if gi < 0 || !r.cfg.Groups[gi].HasOverlay() {
		return r.base
	}
	if v, ok := r.cache.Load(gi); ok {
		return v.(*Compiled)
	}
	c := r.compileWithGroup(gi)
	r.cache.Store(gi, c)
	return c
}

// compileWithGroup 通用层 + 字幕组规则：本组集数规则排在通用规则前面，分隔符追加
func (r *Ruleset) compileWithGroup(gi int) *Compiled {
	g := &r.cfg.Groups[gi]
	cfg := r.cfg.clone()
	cfg.Patterns = append(append([]PatternDef(nil), g.Patterns...), cfg.Patterns...)
	cfg.Separators = appendUnique(cfg.Separators, g.Separators...)
	c, err := compile(cfg)
	if err != nil {
		return r.base // New 已校验过，理论上不会发生
	}
	return c
}

// matchGroup 依次查看开头连续的方括号块（跳过 [搬运] 这类前缀），整体或按 & 拆分后查找已知字幕组
func (r *Ruleset) matchGroup(s string) int {
	for k := 0; k < 3; k++ {
		inner, rest, ok := leadingBracket(s)
		if !ok {
			return -1
		}
		names := append([]string{inner}, strings.FieldsFunc(inner, func(r rune) bool { return r == '&' || r == '＆' })...)
		for _, name := range names {
			if i, ok := r.groupIndex[strings.ToLower(strings.TrimSpace(name))]; ok {
				return i
			}
		}
		s = strings.TrimLeft(rest, " ")
	}
	return -1
}

// leadingBracket 返回开头括号块（[] 或 【】）的内容与其后的剩余文本
func leadingBracket(s string) (inner, rest string, ok bool) {
	open, size := utf8.DecodeRuneInString(s)
	closeR := map[rune]string{'[': "]", '【': "】"}[open]
	if closeR == "" {
		return "", "", false
	}
	body := s[size:]
	end := strings.Index(body, closeR)
	if end <= 0 {
		return "", "", false
	}
	return body[:end], body[end+len(closeR):], true
}
