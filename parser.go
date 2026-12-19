// Package anititleparser 提供基于 TOML 规则驱动的动漫标题结构化解析功能。
// 核心代码只做基础结构切分、词表/正则匹配与锚点消歧，不内置特殊番名补丁；
// 特殊字幕组或特殊番名均可通过用户自定义 TOML 规则补充与覆盖。
package anititleparser

import (
	"sync"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// Parser 动漫标题解析器（只读，并发安全）
type Parser struct {
	rules *ruleset.Ruleset
}

var (
	defaultParserOnce sync.Once
	defaultParserInst *Parser
)

func defaultParser() *Parser {
	defaultParserOnce.Do(func() {
		p, err := New()
		if err != nil {
			panic("AniTitleParser: invalid builtin rules: " + err.Error())
		}
		defaultParserInst = p
	})
	return defaultParserInst
}

// New 创建并发安全的解析器。不传参数时仅加载内置默认规则；
// 可通过 WithRulesDir / WithRulesFile / WithRulesReader 叠加用户规则，或用 WithoutDefaults 跳过内置规则。
func New(opts ...Option) (*Parser, error) {
	rs, err := buildRuleset(opts)
	if err != nil {
		return nil, err
	}
	return &Parser{rules: rs}, nil
}

// Parse 使用内置默认规则解析单个动漫标题（并发安全）
func Parse(title string) *Metadata {
	return defaultParser().Parse(title)
}

// ParseWithTrace 使用内置默认规则解析单个动漫标题并返回诊断轨迹（并发安全）
func ParseWithTrace(title string) (*Metadata, *Trace) {
	return defaultParser().ParseWithTrace(title)
}

// Parse 解析单个动漫标题并返回完整元数据（并发安全）
func (p *Parser) Parse(raw string) *Metadata {
	meta, _ := p.parse(raw, false)
	return meta
}

// ParseWithTrace 解析单个动漫标题并返回元数据与诊断轨迹（并发安全）
func (p *Parser) ParseWithTrace(raw string) (*Metadata, *Trace) {
	return p.parse(raw, true)
}

func (p *Parser) parse(raw string, withTrace bool) (*Metadata, *Trace) {
	meta := &Metadata{}
	s := cleanInput(raw)
	if s == "" {
		if !withTrace {
			return meta, nil
		}
		return meta, &Trace{Raw: raw, AnchorTokIdx: -1}
	}

	// 1. 剥离容器扩展名 + 顶层括号切块
	s, meta.Container = stripExtension(s, p.rules.Base())
	doc := newDocument(raw, s)
	splitBlocks(doc, s)

	// 2. 匹配条件自定义规则（[[rule]]）；若含 replace 则执行替换并重新切块
	rules, matched := p.rules.Match(s, doc.blockTexts())
	if replaced, changed := ruleset.ApplyReplaces(s, matched); changed {
		s = cleanInput(replaced)
		if meta.Container == "" {
			s, meta.Container = stripExtension(s, rules)
		}
		doc = newDocument(raw, s)
		splitBlocks(doc, s)
	}

	// 3. 块内分词 → 标注 → 消歧 → 选字段与提取标题
	tokenizeBlocks(doc, rules)
	var bag candidateBag
	annotate(doc, rules, &bag)
	anchor := disambiguate(doc, &bag)
	selectFields(rules, &bag, meta)
	extractTitle(doc, rules, meta)

	// 4. 应用命中规则中的 set 字段覆盖
	for i := range matched {
		applySet(meta, &matched[i].Set)
	}
	if meta.Collection {
		meta.Episode = 0
	}
	if !withTrace {
		return meta, nil
	}
	return meta, doc.buildTrace(anchor)
}

func applySet(meta *Metadata, s *ruleset.SetSpec) {
	langChanged := false
	if s.TitleZH != nil {
		meta.TitleZH = *s.TitleZH
		langChanged = true
	}
	if s.TitleJP != nil {
		meta.TitleJP = *s.TitleJP
		langChanged = true
	}
	if s.TitleEN != nil {
		meta.TitleEN = *s.TitleEN
		langChanged = true
	}
	if s.Title != nil {
		meta.Title = *s.Title
	} else if langChanged {
		refreshPrimaryTitle(meta, nil)
	}
	if s.Season != nil {
		meta.Season = *s.Season
	}
	if s.Episode != nil {
		meta.Episode = *s.Episode
	}
	if s.EpisodeStart != nil {
		meta.EpisodeStart = *s.EpisodeStart
	}
	if s.EpisodeEnd != nil {
		meta.EpisodeEnd = *s.EpisodeEnd
	}
	if s.Version != nil {
		meta.Version = *s.Version
	}
	if s.Collection != nil {
		meta.Collection = *s.Collection
	}
	if s.Groups != nil {
		meta.Groups = append([]string(nil), s.Groups...)
	}
	if s.Year != nil {
		meta.Year = *s.Year
	}
	if s.Resolution != nil {
		meta.Resolution = *s.Resolution
	}
	if s.Source != nil {
		meta.Source = *s.Source
	}
	if s.VideoCodecs != nil {
		meta.VideoCodecs = append([]string(nil), s.VideoCodecs...)
	}
	if s.AudioCodecs != nil {
		meta.AudioCodecs = append([]string(nil), s.AudioCodecs...)
	}
	if s.Container != nil {
		meta.Container = *s.Container
	}
	if s.SubLangs != nil {
		meta.SubLangs = append([]string(nil), s.SubLangs...)
	}
	if s.SubType != nil {
		meta.SubType = *s.SubType
	}
	if s.Tags != nil {
		meta.Tags = append([]string(nil), s.Tags...)
	}
}
