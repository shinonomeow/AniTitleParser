package anititleparser

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
)

//go:embed rules.toml
var defaultRulesTOML string

// TokenKind 表示词元的语义类别
type TokenKind uint8

const (
	kindUnknown TokenKind = iota
	kindGroup
	kindSeason
	kindEpisode
	kindCollection
	kindVersion
	kindResolution
	kindSource
	kindVideo
	kindAudio
	kindContainer
	kindSubLang
	kindSubType
	kindYear
	kindDate
	kindTag
	kindNoise
)

func (k TokenKind) isRightAnchor() bool {
	switch k {
	case kindEpisode, kindCollection, kindResolution, kindSource,
		kindVideo, kindAudio, kindContainer, kindSubLang, kindSubType,
		kindYear, kindDate, kindTag, kindNoise, kindVersion:
		return true
	default:
		return false
	}
}

type dictEntry struct {
	kind          TokenKind
	norm          string
	norm2         string
	strictContext bool
}

// ============================================================
// TOML 配置结构（4 大类：group / media / tag+noise+context / patch）
// ============================================================

type rulesConfig struct {
	Group   groupConfig   `toml:"group"`
	Media   mediaConfig   `toml:"media"`
	Tag     valueAliasSet `toml:"tag"`
	Noise   noiseConfig   `toml:"noise"`
	Context contextConfig `toml:"context"`
	Patch   patchConfig   `toml:"patch"`
}

type groupConfig struct {
	Values   []string `toml:"values"`
	Suffixes []string `toml:"suffixes"`
}

// valueAliasSet 统一词典配置：values 为标准名（自动匹配自身小写），aliases 为 别名 -> 标准名，expand 为复合展开
type valueAliasSet struct {
	Values  []string            `toml:"values"`
	Aliases map[string]string   `toml:"aliases"`
	Expand  map[string][]string `toml:"expand"`
}

type mediaConfig struct {
	Resolution valueAliasSet  `toml:"resolution"`
	Source     valueAliasSet  `toml:"source"`
	Video      valueAliasSet  `toml:"video"`
	Audio      valueAliasSet  `toml:"audio"`
	Container  valueAliasSet  `toml:"container"`
	Subtitle   subtitleConfig `toml:"subtitle"`
}

type subtitleConfig struct {
	Langs   map[string]string   `toml:"langs"`
	Expand  map[string][]string `toml:"expand"`
	Types   []string            `toml:"types"`
	Aliases map[string]string   `toml:"aliases"`
	Fillers []string            `toml:"fillers"`
}

type noiseConfig struct {
	Exact    []string `toml:"exact"`
	Prefixes []string `toml:"prefixes"`
	Contains []string `toml:"contains"`
}

type contextConfig struct {
	Strict []string `toml:"strict"`
}

type patchConfig struct {
	Keep     []string        `toml:"keep"`
	Replace  []ReplacePatch  `toml:"replace"`
	Override []OverridePatch `toml:"override"`
}

// ReplacePatch 定义预处理阶段的字面量替换补丁
type ReplacePatch struct {
	From string `toml:"from"`
	To   string `toml:"to"`
}

// OverridePatch 定义命中关键字后的字段覆盖补丁
type OverridePatch struct {
	When    []string `toml:"when"`
	Title   string   `toml:"title"`
	TitleZH string   `toml:"title_zh"`
	TitleJP string   `toml:"title_jp"`
	TitleEN string   `toml:"title_en"`
	Group   string   `toml:"group"`
	Season  int      `toml:"season"`
	Episode int      `toml:"episode"`
}

// Rules 是编译后的只读规则集（并发安全，可跨协程共享）
type Rules struct {
	dict          map[string]dictEntry
	groups        map[string]string
	groupSuffixes []string
	noiseBlocks   map[string]bool
	noisePrefixes []string
	noiseContains []string
	subPieces     []subPiece
	protect       []string
	rewriter      *strings.Replacer
	overrides     []OverridePatch
}

var (
	defaultRulesOnce sync.Once
	defaultRulesInst *Rules
)

// DefaultRules 返回内置默认规则集（单例，并发安全）
func DefaultRules() *Rules {
	defaultRulesOnce.Do(func() {
		cfg, err := decodeRulesString(defaultRulesTOML)
		if err != nil {
			panic("AniTitleParser: invalid embedded rules.toml: " + err.Error())
		}
		defaultRulesInst = compileRules(cfg)
	})
	return defaultRulesInst
}

// LoadRulesDir 加载内置默认规则，并按文件名字典序叠加读取 dir 目录下的所有 *.toml 补丁文件
func LoadRulesDir(dir string) (*Rules, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read patch dir %q: %w", dir, err)
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && hasSuffixFoldASCII(e.Name(), ".toml") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(paths)
	return LoadRulesFiles(paths...)
}

// LoadRulesFiles 加载内置默认规则，并按顺序叠加读取指定的 TOML 补丁文件
func LoadRulesFiles(paths ...string) (*Rules, error) {
	cfg, err := decodeRulesString(defaultRulesTOML)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read patch file %q: %w", path, err)
		}
		patch, err := decodeRulesString(string(data))
		if err != nil {
			return nil, fmt.Errorf("decode patch file %q: %w", path, err)
		}
		mergeRulesConfig(cfg, patch)
	}
	return compileRules(cfg), nil
}

// LoadRulesReader 加载内置默认规则，并叠加读取单个 TOML 流
func LoadRulesReader(r io.Reader) (*Rules, error) {
	cfg, err := decodeRulesString(defaultRulesTOML)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	patch, err := decodeRulesString(string(data))
	if err != nil {
		return nil, err
	}
	mergeRulesConfig(cfg, patch)
	return compileRules(cfg), nil
}

func decodeRulesString(src string) (*rulesConfig, error) {
	cfg := &rulesConfig{}
	if _, err := toml.Decode(src, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func mergeRulesConfig(dst, src *rulesConfig) {
	dst.Group.Values = append(dst.Group.Values, src.Group.Values...)
	dst.Group.Suffixes = append(dst.Group.Suffixes, src.Group.Suffixes...)

	mergeValueAliasSet(&dst.Media.Resolution, &src.Media.Resolution)
	mergeValueAliasSet(&dst.Media.Source, &src.Media.Source)
	mergeValueAliasSet(&dst.Media.Video, &src.Media.Video)
	mergeValueAliasSet(&dst.Media.Audio, &src.Media.Audio)
	mergeValueAliasSet(&dst.Media.Container, &src.Media.Container)

	dst.Media.Subtitle.Langs = mergeStrMap(dst.Media.Subtitle.Langs, src.Media.Subtitle.Langs)
	dst.Media.Subtitle.Expand = mergeStrListMap(dst.Media.Subtitle.Expand, src.Media.Subtitle.Expand)
	dst.Media.Subtitle.Types = append(dst.Media.Subtitle.Types, src.Media.Subtitle.Types...)
	dst.Media.Subtitle.Aliases = mergeStrMap(dst.Media.Subtitle.Aliases, src.Media.Subtitle.Aliases)
	dst.Media.Subtitle.Fillers = append(dst.Media.Subtitle.Fillers, src.Media.Subtitle.Fillers...)

	mergeValueAliasSet(&dst.Tag, &src.Tag)

	dst.Noise.Exact = append(dst.Noise.Exact, src.Noise.Exact...)
	dst.Noise.Prefixes = append(dst.Noise.Prefixes, src.Noise.Prefixes...)
	dst.Noise.Contains = append(dst.Noise.Contains, src.Noise.Contains...)
	dst.Context.Strict = append(dst.Context.Strict, src.Context.Strict...)

	dst.Patch.Keep = append(dst.Patch.Keep, src.Patch.Keep...)
	dst.Patch.Replace = append(dst.Patch.Replace, src.Patch.Replace...)
	dst.Patch.Override = append(dst.Patch.Override, src.Patch.Override...)
}

func mergeValueAliasSet(dst, src *valueAliasSet) {
	dst.Values = append(dst.Values, src.Values...)
	dst.Aliases = mergeStrMap(dst.Aliases, src.Aliases)
	dst.Expand = mergeStrListMap(dst.Expand, src.Expand)
}

func mergeStrMap(dst, src map[string]string) map[string]string {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string]string, len(src))
	}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func mergeStrListMap(dst, src map[string][]string) map[string][]string {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string][]string, len(src))
	}
	for k, vals := range src {
		dst[k] = append([]string(nil), vals...)
	}
	return dst
}

func compileRules(cfg *rulesConfig) *Rules {
	r := &Rules{
		dict:          make(map[string]dictEntry, 160),
		groups:        make(map[string]string, len(cfg.Group.Values)),
		groupSuffixes: append([]string(nil), cfg.Group.Suffixes...),
		noiseBlocks:   make(map[string]bool, len(cfg.Noise.Exact)),
		noisePrefixes: append([]string(nil), cfg.Noise.Prefixes...),
		noiseContains: append([]string(nil), cfg.Noise.Contains...),
		overrides:     append([]OverridePatch(nil), cfg.Patch.Override...),
	}

	addSet := func(set *valueAliasSet, kind TokenKind) {
		for _, v := range set.Values {
			if v != "" {
				r.dict[strings.ToLower(v)] = dictEntry{kind: kind, norm: v}
			}
		}
		for alias, norm := range set.Aliases {
			if alias != "" {
				r.dict[strings.ToLower(alias)] = dictEntry{kind: kind, norm: norm}
			}
		}
		for key, norms := range set.Expand {
			if len(norms) == 0 {
				continue
			}
			e := dictEntry{kind: kind, norm: norms[0]}
			if len(norms) > 1 {
				e.norm2 = norms[1]
			}
			r.dict[strings.ToLower(key)] = e
		}
	}

	addSet(&cfg.Media.Resolution, kindResolution)
	addSet(&cfg.Media.Source, kindSource)
	addSet(&cfg.Media.Video, kindVideo)
	addSet(&cfg.Media.Audio, kindAudio)
	addSet(&cfg.Media.Container, kindContainer)
	addSet(&cfg.Tag, kindTag)

	// 字幕语言与类型
	for alias, lang := range cfg.Media.Subtitle.Langs {
		if alias != "" {
			r.dict[strings.ToLower(alias)] = dictEntry{kind: kindSubLang, norm: lang}
		}
	}
	for key, langs := range cfg.Media.Subtitle.Expand {
		if len(langs) == 0 {
			continue
		}
		e := dictEntry{kind: kindSubLang, norm: langs[0]}
		if len(langs) > 1 {
			e.norm2 = langs[1]
		}
		r.dict[strings.ToLower(key)] = e
	}
	for _, t := range cfg.Media.Subtitle.Types {
		if t != "" {
			r.dict[strings.ToLower(t)] = dictEntry{kind: kindSubType, norm: t}
		}
	}
	for alias, typ := range cfg.Media.Subtitle.Aliases {
		if alias != "" {
			r.dict[strings.ToLower(alias)] = dictEntry{kind: kindSubType, norm: typ}
		}
	}

	// 编译中文连写字幕/媒体块扫描词表（从 [media.subtitle] + [media.container] 自动汇总并按长度降序排列）
	seenPiece := make(map[string]bool, 48)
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
		r.subPieces = append(r.subPieces, subPiece{text: key, kind: kind, norm: norm, asciiFold: isASCII})
	}
	for k, lang := range cfg.Media.Subtitle.Langs {
		// 仅把非 ASCII 语言词根（如 简/繁/日/英）纳入中文连写扫描，避免短 ASCII 词误拼接
		if len(k) > 0 && k[0] >= utf8.RuneSelf {
			addPiece(k, kindSubLang, lang)
		}
	}
	for _, typ := range cfg.Media.Subtitle.Types {
		addPiece(typ, kindSubType, typ)
	}
	for alias, typ := range cfg.Media.Subtitle.Aliases {
		addPiece(alias, kindSubType, typ)
	}
	for _, filler := range cfg.Media.Subtitle.Fillers {
		addPiece(filler, kindNoise, "")
	}
	for _, c := range cfg.Media.Container.Values {
		if len(c) >= 3 { // 如 MP4 / MKV，避免 2 字节 TS 误拼
			addPiece(c, kindContainer, c)
		}
	}
	sort.Slice(r.subPieces, func(i, j int) bool {
		if len(r.subPieces[i].text) != len(r.subPieces[j].text) {
			return len(r.subPieces[i].text) > len(r.subPieces[j].text)
		}
		return r.subPieces[i].text < r.subPieces[j].text
	})

	// 噪声词
	for _, n := range cfg.Noise.Exact {
		if n != "" {
			low := strings.ToLower(n)
			r.dict[low] = dictEntry{kind: kindNoise}
			r.noiseBlocks[low] = true
		}
	}

	// 统一应用 [context] strict 标记
	for _, w := range cfg.Context.Strict {
		low := strings.ToLower(w)
		if e, ok := r.dict[low]; ok {
			e.strictContext = true
			r.dict[low] = e
		}
	}

	// 字幕组表
	for _, g := range cfg.Group.Values {
		if g != "" {
			r.groups[strings.ToLower(g)] = g
		}
	}

	// keep 短语去重并按长度降序排列（最长匹配优先）
	seen := make(map[string]bool, len(cfg.Patch.Keep))
	for _, ph := range cfg.Patch.Keep {
		if ph != "" && !seen[ph] {
			seen[ph] = true
			r.protect = append(r.protect, ph)
		}
	}
	sort.Slice(r.protect, func(i, j int) bool {
		return len(r.protect[i]) > len(r.protect[j])
	})

	// replace 预处理补丁编译成单个 strings.Replacer
	if len(cfg.Patch.Replace) > 0 {
		pairs := make([]string, 0, len(cfg.Patch.Replace)*2)
		for _, rw := range cfg.Patch.Replace {
			if rw.From != "" {
				pairs = append(pairs, rw.From, rw.To)
			}
		}
		if len(pairs) > 0 {
			r.rewriter = strings.NewReplacer(pairs...)
		}
	}

	return r
}

func (r *Rules) lookupDict(s string) (dictEntry, bool) {
	if len(s) == 0 || len(s) > 32 {
		return dictEntry{}, false
	}
	var buf [32]byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	e, ok := r.dict[string(buf[:len(s)])]
	return e, ok
}

func (r *Rules) lookupGroup(s string) (string, bool) {
	if len(s) == 0 || len(s) > 64 {
		return "", false
	}
	var buf [64]byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	v, ok := r.groups[string(buf[:len(s)])]
	return v, ok
}

func (r *Rules) hasGroupSuffix(s string) bool {
	for _, suf := range r.groupSuffixes {
		if suf[0] < utf8.RuneSelf {
			if len(s) > len(suf) && hasSuffixFoldASCII(s, suf) {
				return true
			}
		} else if len(s) > len(suf) && strings.HasSuffix(s, suf) {
			return true
		}
	}
	return false
}

func (r *Rules) isNoiseBlock(raw string) bool {
	if len(raw) <= 48 {
		var buf [48]byte
		for i := 0; i < len(raw); i++ {
			c := raw[i]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			buf[i] = c
		}
		if r.noiseBlocks[string(buf[:len(raw)])] {
			return true
		}
	}
	for _, pre := range r.noisePrefixes {
		if strings.HasPrefix(raw, pre) {
			return true
		}
	}
	for _, sub := range r.noiseContains {
		if strings.Contains(raw, sub) {
			return true
		}
	}
	return isMonthBroadcastTag(raw)
}

func (r *Rules) isNoiseToken(s string) bool {
	for _, pre := range r.noisePrefixes {
		if strings.HasPrefix(s, pre) {
			return true
		}
	}
	for _, sub := range r.noiseContains {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return isMonthBroadcastTag(s)
}
