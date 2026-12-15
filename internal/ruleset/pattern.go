package ruleset

import (
	"fmt"
	"regexp"
	"strings"
)

// 集数规则：用正则（Go regexp / RE2 语法）描述"文字 + 数字"的结构，识别季度、集数、合集、版本。
//
//	[[pattern]]
//	regex = 'S(?P<season>\d+)E(?P<episode>\d+(?:\.5)?)'
//
// 约定：
//   - 自动整词匹配（等价于 ^(?i:...)$），大小写不敏感
//   - 命名分组即槽位：season / episode / episode_end / version；其余分组用匿名分组
//   - 槽位内容自动转数字：阿拉伯数字、中文数字（十二）、序数（2nd）、英文序数词（second）、罗马数字（Ⅱ）；
//     episode 允许 ".5" 后缀（半集）
//   - tokens = N 时匹配连续 N 个词元的原文（含中间分隔符），如 "2nd Season"
//   - kind 缺省时按槽位推断：episode_end → collection，episode → episode，season → season，version → version

// PatternDef TOML 中的模板定义
type PatternDef struct {
	ID      string `toml:"id"`
	Regex   string `toml:"regex"`
	Tokens  int    `toml:"tokens"`
	Kind    string `toml:"kind"` // season / episode / collection / version
	Tag     string `toml:"tag"`  // 命中时附加的标签（如 END）
	Disable bool   `toml:"disable"`
}

// Pattern 编译后的模板
type Pattern struct {
	ID     string
	Source string
	Kind   TokenKind
	Tag    string
	tokens int
	re     *regexp.Regexp
	slots  []Slot // 与 re 的子匹配一一对应
}

// Slot 数字槽位
type Slot uint8

const (
	SlotNone Slot = iota
	SlotSeason
	SlotEpisode
	SlotEpisodeEnd
	SlotVersion
)

var slotNames = map[string]Slot{
	"season":      SlotSeason,
	"episode":     SlotEpisode,
	"episode_end": SlotEpisodeEnd,
	"version":     SlotVersion,
}

// TokenCount 模板需要的连续词元数
func (p *Pattern) TokenCount() int { return p.tokens }

// PatternMatch 一次匹配的捕获结果
type PatternMatch struct {
	Season, Episode, EpisodeEnd, Version int
	HasSeason, HasEpisode, HasEnd        bool
	Point5                               bool
	EpisodeRaw                           string
}

// Match 用整段文本匹配模板
func (p *Pattern) Match(text string) (PatternMatch, bool) {
	var m PatternMatch
	loc := p.re.FindStringSubmatchIndex(text)
	if loc == nil {
		return m, false
	}
	epSt, epEd, verSt, verEd := -1, -1, -1, -1
	for i, slot := range p.slots {
		st, ed := loc[2*i+2], loc[2*i+3]
		if slot == SlotNone || st < 0 {
			continue
		}
		raw := text[st:ed]
		v, half, ok := parseNumber(raw)
		if !ok {
			return PatternMatch{}, false
		}
		switch slot {
		case SlotSeason:
			m.Season, m.HasSeason = v, true
		case SlotEpisode:
			m.Episode, m.HasEpisode, m.Point5, m.EpisodeRaw = v, true, half, raw
			epSt, epEd = st, ed
		case SlotEpisodeEnd:
			m.EpisodeEnd, m.HasEnd = v, true
		case SlotVersion:
			m.Version = v
			verSt, verEd = st, ed
		}
	}
	// 08v2：集数原文带上紧随其后的版本号
	if epSt >= 0 && verSt == epEd+1 {
		m.EpisodeRaw = text[epSt:verEd]
	}
	if !m.valid() {
		return PatternMatch{}, false
	}
	return m, true
}

func (m *PatternMatch) valid() bool {
	if m.HasSeason && (m.Season < 1 || m.Season > 30) {
		return false
	}
	if m.HasEpisode && !validEpisode(m.Episode, m.EpisodeRaw) {
		return false
	}
	if m.HasEnd {
		if !m.HasEpisode {
			m.Episode = 1 // 全12话：起始集默认为 1
		}
		if m.EpisodeEnd <= m.Episode || m.EpisodeEnd > 3000 {
			return false
		}
	}
	return m.Version == 0 || (m.Version >= 1 && m.Version <= 9)
}

func validEpisode(n int, raw string) bool {
	if n > 2000 {
		return false
	}
	return !(len(raw) == 4 && n >= 1950 && n <= 2099) // 4 位年份不是集数
}

// --- 编译 ---

func compilePatterns(defs []PatternDef) ([]*Pattern, error) {
	out := make([]*Pattern, 0, len(defs))
	for _, d := range defs {
		if d.Disable {
			continue
		}
		p, err := compilePattern(d)
		if err != nil {
			return nil, fmt.Errorf("pattern %q: %w", d.Regex, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func compilePattern(d PatternDef) (*Pattern, error) {
	if strings.TrimSpace(d.Regex) == "" {
		return nil, fmt.Errorf("empty regex")
	}
	re, err := regexp.Compile(`^(?i:` + d.Regex + `)$`)
	if err != nil {
		return nil, err
	}
	p := &Pattern{ID: d.ID, Source: d.Regex, Tag: d.Tag, tokens: max(d.Tokens, 1), re: re}
	used := map[Slot]bool{}
	for _, name := range re.SubexpNames()[1:] {
		slot := SlotNone
		if name != "" {
			s, ok := slotNames[name]
			if !ok {
				return nil, fmt.Errorf("unknown group name %q (allowed: season, episode, episode_end, version)", name)
			}
			slot = s
			used[s] = true
		}
		p.slots = append(p.slots, slot)
	}
	if p.Kind, err = patternKind(d.Kind, used); err != nil {
		return nil, err
	}
	return p, nil
}

func patternKind(explicit string, slots map[Slot]bool) (TokenKind, error) {
	switch explicit {
	case "season":
		return KindSeason, nil
	case "episode":
		return KindEpisode, nil
	case "collection":
		return KindCollection, nil
	case "version":
		return KindVersion, nil
	case "":
	default:
		return KindUnknown, fmt.Errorf("unknown kind %q", explicit)
	}
	switch {
	case slots[SlotEpisodeEnd]:
		return KindCollection, nil
	case slots[SlotEpisode]:
		return KindEpisode, nil
	case slots[SlotSeason]:
		return KindSeason, nil
	case slots[SlotVersion]:
		return KindVersion, nil
	}
	return KindUnknown, fmt.Errorf("cannot infer kind: no season/episode/version group, set kind explicitly")
}

// --- 数字转换 ---

// parseNumber 自动识别：阿拉伯数字（可带 .5）、中文数字、序数 2nd、英文序数词、罗马数字
func parseNumber(s string) (v int, half bool, ok bool) {
	if body, found := strings.CutSuffix(s, ".5"); found && body != "" {
		v, ok = parseUint(body)
		return v, true, ok
	}
	if v, ok = parseUint(s); ok {
		return v, false, true
	}
	if v, ok = parseChinese(s); ok {
		return v, false, true
	}
	if len(s) >= 3 {
		switch strings.ToLower(s[len(s)-2:]) {
		case "st", "nd", "rd", "th":
			if v, ok = parseUint(s[:len(s)-2]); ok {
				return v, false, true
			}
		}
	}
	if v, ok = lookupFold(ordinalWords, s); ok {
		return v, false, true
	}
	v, ok = lookupFold(romanNumbers, s)
	return v, false, ok
}

var ordinalWords = map[string]int{
	"first": 1, "second": 2, "third": 3, "fourth": 4, "fifth": 5,
	"sixth": 6, "seventh": 7, "eighth": 8, "ninth": 9, "tenth": 10,
}

var romanNumbers = map[string]int{
	"I": 1, "II": 2, "III": 3, "IV": 4, "V": 5, "VI": 6, "VII": 7, "VIII": 8, "IX": 9, "X": 10,
	"Ⅰ": 1, "Ⅱ": 2, "Ⅲ": 3, "Ⅳ": 4, "Ⅴ": 5, "Ⅵ": 6, "Ⅶ": 7, "Ⅷ": 8, "Ⅸ": 9, "Ⅹ": 10,
}

func lookupFold(m map[string]int, s string) (int, bool) {
	for k, v := range m {
		if strings.EqualFold(k, s) {
			return v, true
		}
	}
	return 0, false
}

func cnDigit(r rune) int {
	if i := strings.IndexRune("一二三四五六七八九十", r); i >= 0 {
		return i/3 + 1 // 每个汉字 3 字节
	}
	return -1
}

// parseChinese 支持 一~九十九
func parseChinese(s string) (int, bool) {
	var d [3]int
	n := 0
	for _, r := range s {
		if n == len(d) {
			return 0, false
		}
		if d[n] = cnDigit(r); d[n] < 0 {
			return 0, false
		}
		n++
	}
	switch {
	case n == 1:
		return d[0], true
	case n == 2 && d[0] == 10 && d[1] < 10:
		return 10 + d[1], true
	case n == 2 && d[1] == 10 && d[0] < 10:
		return d[0] * 10, true
	case n == 3 && d[1] == 10 && d[0] < 10 && d[2] < 10:
		return d[0]*10 + d[2], true
	}
	return 0, false
}

func parseUint(s string) (int, bool) {
	if s == "" || len(s) > 9 {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, true
}
