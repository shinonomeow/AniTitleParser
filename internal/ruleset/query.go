package ruleset

import (
	"strings"
	"unicode/utf8"
)

// LookupDict 零分配大小写无关查询词典
func (c *Compiled) LookupDict(s string) (DictEntry, bool) {
	if len(s) == 0 || len(s) > 32 {
		return DictEntry{}, false
	}
	var buf [32]byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		buf[i] = ch
	}
	e, ok := c.dict[string(buf[:len(s)])]
	return e, ok
}

// LookupGroup 零分配查询已知字幕组
func (c *Compiled) LookupGroup(s string) (string, bool) {
	if len(s) == 0 || len(s) > 64 {
		return "", false
	}
	var buf [64]byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		buf[i] = ch
	}
	v, ok := c.groups[string(buf[:len(s)])]
	return v, ok
}

// HasGroupSuffix 判断文本是否带有常见字幕组后缀
func (c *Compiled) HasGroupSuffix(s string) bool {
	for _, suf := range c.groupSuffixes {
		if len(s) <= len(suf) {
			continue
		}
		if suf[0] < utf8.RuneSelf {
			if hasSuffixFoldASCII(s, suf) {
				return true
			}
		} else if strings.HasSuffix(s, suf) {
			return true
		}
	}
	return false
}

// IsNoiseBlock 判断整个括号块是否为噪声块
func (c *Compiled) IsNoiseBlock(raw string) bool {
	if len(raw) <= 48 {
		var buf [48]byte
		for i := 0; i < len(raw); i++ {
			ch := raw[i]
			if ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			buf[i] = ch
		}
		if c.noiseBlocks[string(buf[:len(raw)])] {
			return true
		}
	}
	return c.IsNoiseText(raw)
}

// IsNoiseText 判断文本是否命中噪声前缀或包含子串
func (c *Compiled) IsNoiseText(s string) bool {
	for _, pre := range c.noisePrefixes {
		if strings.HasPrefix(s, pre) {
			return true
		}
	}
	for _, sub := range c.noiseContains {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// HasProtect 返回是否配置了原子保护短语
func (c *Compiled) HasProtect() bool {
	return len(c.protect) > 0
}

// MatchProtectedAt 检查 s[pos:] 是否命中某个原子保护短语（最长优先），返回匹配字节长度
func (c *Compiled) MatchProtectedAt(s string, pos int) (int, bool) {
	if pos >= len(s) {
		return 0, false
	}
	candidates := c.protectByFirst[s[pos]]
	if len(candidates) == 0 {
		return 0, false
	}
	rem := s[pos:]
	for _, ph := range candidates {
		if strings.HasPrefix(rem, ph) {
			return len(ph), true
		}
	}
	return 0, false
}

// CompoundPieces 返回编译后的连写复合标签切片表
func (c *Compiled) CompoundPieces() []CompoundPiece {
	return c.compoundPieces
}

// Rewriter 返回预处理替换器（可能为 nil）
func (c *Compiled) Rewriter() *strings.Replacer {
	return c.rewriter
}

// Overrides 返回字段覆盖补丁列表
func (c *Compiled) Overrides() []OverridePatch {
	return c.overrides
}

// SubLangOrder 返回字幕语言的排序权重（越小越靠前）
func (c *Compiled) SubLangOrder(lang string) int {
	if ord, ok := c.subLangOrder[lang]; ok {
		return ord
	}
	return len(c.subLangOrder) + 1
}

// SubTypePriority 返回字幕类型的优先级（越大优先级越高）
func (c *Compiled) SubTypePriority(typ string) int {
	if p, ok := c.subTypePriority[typ]; ok {
		return p
	}
	return 1
}

func hasSuffixFoldASCII(s, lowerSuffix string) bool {
	if len(s) < len(lowerSuffix) {
		return false
	}
	tail := s[len(s)-len(lowerSuffix):]
	for i := 0; i < len(tail); i++ {
		ch := tail[i]
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		if ch != lowerSuffix[i] {
			return false
		}
	}
	return true
}
