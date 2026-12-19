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

// Parse 解析单个动漫标题并返回完整元数据（并发安全）
func (p *Parser) Parse(raw string) *Metadata {
	meta := &Metadata{}
	s := cleanInput(raw)
	if s == "" {
		return meta
	}

	// 1. 剥离容器扩展名 + 配对括号切块
	s, meta.Container = stripExtension(s, p.rules.Base())
	doc := newDocument(s)
	splitBlocks(doc, s)

	// 2. 匹配条件自定义规则（[[rule]]）；若含 replace 则执行替换并重新切块
	rules, matched := p.rules.Match(s, doc.blockTexts())
	if replaced, changed := ruleset.ApplyReplaces(s, matched); changed {
		s = cleanInput(replaced)
		if meta.Container == "" {
			s, meta.Container = stripExtension(s, rules)
		}
		doc = newDocument(s)
		splitBlocks(doc, s)
	}

	// 3. 整块快判 → 无限划分（分隔符/exact/空白）→ 标注 → 消歧 → 选字段与提取标题
	var bag candidateBag
	annotateWholeBlocks(doc, rules, &bag)
	refineBlocks(doc, rules)
	annotate(doc, rules, &bag)
	disambiguate(doc, rules, &bag)
	selectFields(rules, &bag, meta)
	extractTitle(doc, rules, meta)

	// 4. 应用命中规则中的 set 字段覆盖
	for i := range matched {
		applySet(meta, &matched[i].Set)
	}
	if meta.Collection {
		meta.Episode = 0
	}
	return meta
}

func applySet(meta *Metadata, s *ruleset.SetSpec) {
	langChanged := setPtr(&meta.TitleZH, s.TitleZH)
	if setPtr(&meta.TitleJP, s.TitleJP) {
		langChanged = true
	}
	if setPtr(&meta.TitleEN, s.TitleEN) {
		langChanged = true
	}
	if !setPtr(&meta.Title, s.Title) && langChanged {
		refreshPrimaryTitle(meta, nil)
	}
	setPtr(&meta.Season, s.Season)
	setPtr(&meta.Episode, s.Episode)
	setPtr(&meta.EpisodeStart, s.EpisodeStart)
	setPtr(&meta.EpisodeEnd, s.EpisodeEnd)
	setPtr(&meta.Version, s.Version)
	setPtr(&meta.Collection, s.Collection)
	setSlice(&meta.Groups, s.Groups)
	setPtr(&meta.Year, s.Year)
	setPtr(&meta.Resolution, s.Resolution)
	setPtr(&meta.Source, s.Source)
	setSlice(&meta.VideoCodecs, s.VideoCodecs)
	setSlice(&meta.AudioCodecs, s.AudioCodecs)
	setPtr(&meta.Container, s.Container)
	setSlice(&meta.SubLangs, s.SubLangs)
	setPtr(&meta.SubType, s.SubType)
	setSlice(&meta.Tags, s.Tags)
}

func setPtr[T any](dst, src *T) bool {
	if src == nil {
		return false
	}
	*dst = *src
	return true
}

func setSlice[T any](dst *[]T, src []T) {
	if src != nil {
		*dst = append([]T(nil), src...)
	}
}
