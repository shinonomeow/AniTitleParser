package ruleset

import "strings"

// 以下为 Compiled 的查询方法，词表一律按小写存储、按小写查询。

// LookupDict 查词表（大小写无关）
func (c *Compiled) LookupDict(s string) (DictEntry, bool) {
	e, ok := c.dict[strings.ToLower(s)]
	return e, ok
}

// LookupGroup 查已知字幕组，返回规范名
func (c *Compiled) LookupGroup(s string) (string, bool) {
	name, ok := c.groups[strings.ToLower(s)]
	return name, ok
}

// HasGroupSuffix 文本是否以常见字幕组后缀结尾（如 字幕组、-raws），且后缀前还有内容
func (c *Compiled) HasGroupSuffix(s string) bool {
	low := strings.ToLower(s)
	for _, suf := range c.groupSuffixes {
		if len(low) > len(suf) && strings.HasSuffix(low, suf) {
			return true
		}
	}
	return false
}

// IsNoiseBlock 整个括号块是否为噪声
func (c *Compiled) IsNoiseBlock(raw string) bool {
	return c.noiseBlocks[strings.ToLower(raw)] || c.IsNoiseText(raw)
}

// IsNoiseText 文本是否命中噪声前缀、噪声子串或噪声正则
func (c *Compiled) IsNoiseText(s string) bool {
	for _, re := range c.noiseRegex {
		if re.MatchString(s) {
			return true
		}
	}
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

// CompoundPieces 连写切片表（glued 词条与填充字，小写、按长度降序）
func (c *Compiled) CompoundPieces() []CompoundPiece { return c.compoundPieces }

// SubLangOrder 字幕语言的排序位置（越小越靠前）
func (c *Compiled) SubLangOrder(lang string) int {
	if ord, ok := c.subLangOrder[lang]; ok {
		return ord
	}
	return len(c.subLangOrder) + 1
}

// SubTypePriority 字幕类型优先级（越大越优先，未配置为 1）
func (c *Compiled) SubTypePriority(typ string) int {
	if p, ok := c.subTypePriority[typ]; ok {
		return p
	}
	return 1
}
