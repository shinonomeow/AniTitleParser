package ruleset

import (
	"fmt"
	"regexp"
	"strings"
)

// PatternDef TOML 中的季/集/合集/版本正则定义
type PatternDef struct {
	ID      string `toml:"id"`
	Regex   string `toml:"regex"`
	Tag     string `toml:"tag"`
	Exact   bool   `toml:"exact"`
	Disable bool   `toml:"disable"`
}

// Pattern 编译后的结构化数字正则模板
type Pattern struct {
	ID       string
	Source   string
	Kind     TokenKind
	Tag      string
	Exact    bool
	re       *regexp.Regexp
	prefixRe *regexp.Regexp // exact = true 时用于分词阶段前缀匹配 ^(?i:...)
	slots    []Slot
}

// Slot 数字槽位
type Slot uint8

const (
	SlotNone Slot = iota
	SlotSeason
	SlotEpisode
	SlotEpisodeEnd
	SlotVersion
	SlotYear
	SlotMonth
	SlotDay
)

var slotNames = map[string]Slot{
	"season":      SlotSeason,
	"episode":     SlotEpisode,
	"episode_end": SlotEpisodeEnd,
	"version":     SlotVersion,
	"year":        SlotYear,
	"month":       SlotMonth,
	"day":         SlotDay,
}

// PatternMatch 一次正则匹配的捕获结果
type PatternMatch struct {
	Season, Episode, EpisodeEnd, Version int
	Year, Month, Day                     int
	HasSeason, HasEpisode, HasEnd        bool
	HasYear, HasMonth, HasDay            bool
	Point5                               bool
	EpisodeRaw                           string
}

// Match 用整段文本匹配模板并校验数值合理性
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
		case SlotYear:
			m.Year, m.HasYear = v, true
		case SlotMonth:
			m.Month, m.HasMonth = v, true
		case SlotDay:
			m.Day, m.HasDay = v, true
		}
	}
	if epSt >= 0 && verSt == epEd+1 {
		m.EpisodeRaw = text[epSt:verEd]
	}
	if !m.valid() {
		return PatternMatch{}, false
	}
	return m, true
}

// MatchPrefix 在分词阶段匹配文本前缀并同时校验槽位数值（如排除 4 位年份、超大数字）
func (p *Pattern) MatchPrefix(s string) int {
	if p.prefixRe == nil {
		return 0
	}
	loc := p.prefixRe.FindStringIndex(s)
	if loc == nil || loc[1] <= 0 {
		return 0
	}
	if _, ok := p.Match(s[:loc[1]]); !ok {
		return 0
	}
	return loc[1]
}

func (m *PatternMatch) valid() bool {
	if m.HasSeason && (m.Season < 1 || m.Season > 30) {
		return false
	}
	if m.HasEpisode && !ValidEpisode(m.Episode, m.EpisodeRaw) {
		return false
	}
	if m.HasEnd {
		if !m.HasEpisode {
			m.Episode = 1
		}
		if m.EpisodeEnd <= m.Episode || m.EpisodeEnd > 3000 {
			return false
		}
	}
	if m.HasYear && (m.Year < 1950 || m.Year > 2099) {
		return false
	}
	if m.HasMonth && (m.Month < 1 || m.Month > 12) {
		return false
	}
	if m.HasDay && (m.Day < 1 || m.Day > 31) {
		return false
	}
	return m.Version == 0 || (m.Version >= 1 && m.Version <= 9)
}

// ValidEpisode 判断集数数值是否合理（排除大于 2000 的大数及 1950..2099 年份）
func ValidEpisode(n int, raw string) bool {
	if n > 2000 {
		return false
	}
	return !(len(raw) == 4 && n >= 1950 && n <= 2099)
}

func compilePatterns(kind TokenKind, defs []PatternDef) ([]*Pattern, error) {
	out := make([]*Pattern, 0, len(defs))
	for _, d := range defs {
		if d.Disable {
			continue
		}
		p, err := compilePattern(kind, d)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", kind, d.Regex, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func compilePattern(kind TokenKind, d PatternDef) (*Pattern, error) {
	if strings.TrimSpace(d.Regex) == "" {
		return nil, fmt.Errorf("empty regex")
	}
	re, err := regexp.Compile(`^(?i:` + d.Regex + `)$`)
	if err != nil {
		return nil, err
	}
	p := &Pattern{ID: d.ID, Source: d.Regex, Kind: kind, Tag: d.Tag, Exact: d.Exact, re: re}
	if d.Exact {
		p.prefixRe, err = regexp.Compile(`^(?i:` + d.Regex + `)`)
		if err != nil {
			return nil, err
		}
	}
	for _, name := range re.SubexpNames()[1:] {
		slot := SlotNone
		if name != "" {
			s, ok := slotNames[name]
			if !ok {
				return nil, fmt.Errorf("unknown group name %q (allowed: season, episode, episode_end, version, year, month, day)", name)
			}
			slot = s
		}
		p.slots = append(p.slots, slot)
	}
	return p, nil
}

// parseNumber 自动转换：阿拉伯数字（可带 .5）、中文数字、序数 2nd、英文序数词、罗马数字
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
		return i/3 + 1
	}
	return -1
}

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
