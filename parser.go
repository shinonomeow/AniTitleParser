// Package anititleparser 提供零正则的本地动漫标题结构化解析功能，
// 采用「预处理规整 → Document IR 词法切分 → 无副作用候选标注 → 区域上下文消歧 → 置信度裁决」分层架构，
// 内置默认 TOML 规则并支持从用户补丁目录动态加载叠加自定义 TOML 补丁。
package anititleparser

import (
	"sync"

	"github.com/shinonomeow/AniTitleParser/internal/pipeline"
	"github.com/shinonomeow/AniTitleParser/internal/resolver"
)

// Parser 动漫标题解析器（只读，可跨协程共享）
type Parser struct {
	engine *pipeline.Engine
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

// New 创建并发安全的解析器。不传参数时只使用内置规则；
// 通过 WithRulesDir / WithRulesFile / WithRulesReader 叠加用户规则，WithoutDefaults 跳过内置规则。
func New(opts ...Option) (*Parser, error) {
	rs, err := buildRuleset(opts)
	if err != nil {
		return nil, err
	}
	return &Parser{engine: pipeline.New(rs)}, nil
}

// Parse 使用默认规则解析单个动漫标题并返回完整元数据（并发安全，复用全局对象池）
func Parse(title string) *Metadata {
	return defaultParser().Parse(title)
}

// ParseWithTrace 使用默认规则解析单个动漫标题并返回完整元数据与诊断 Trace（并发安全）
func ParseWithTrace(title string) (*Metadata, *Trace) {
	return defaultParser().ParseWithTrace(title)
}

// Parse 解析单个动漫标题并返回完整元数据（并发安全）
func (p *Parser) Parse(raw string) *Metadata {
	res := p.engine.Parse(raw)
	return metadataFromResult(&res)
}

// ParseWithTrace 解析单个动漫标题并返回完整元数据与可观测诊断 Trace（并发安全）
func (p *Parser) ParseWithTrace(raw string) (*Metadata, *Trace) {
	res, tr := p.engine.ParseWithTrace(raw)
	return metadataFromResult(&res), traceFromInternal(&tr)
}

func metadataFromResult(res *resolver.Result) *Metadata {
	return &Metadata{
		Title:        res.Title,
		TitleZH:      res.TitleZH,
		TitleJP:      res.TitleJP,
		TitleEN:      res.TitleEN,
		Season:       res.Season,
		SeasonRaw:    res.SeasonRaw,
		Episode:      res.Episode,
		EpisodeRaw:   res.EpisodeRaw,
		Point5:       res.Point5,
		Version:      res.Version,
		Collection:   res.Collection,
		EpisodeStart: res.EpisodeStart,
		EpisodeEnd:   res.EpisodeEnd,
		Groups:       res.Groups,
		Year:         res.Year,
		ReleaseDate:  res.ReleaseDate,
		Resolution:   res.Resolution,
		Source:       res.Source,
		VideoCodecs:  res.VideoCodecs,
		AudioCodecs:  res.AudioCodecs,
		Container:    res.Container,
		SubLangs:     res.SubLangs,
		SubType:      res.SubType,
		Tags:         res.Tags,
	}
}

func traceFromInternal(tr *resolver.Trace) *Trace {
	out := &Trace{
		Raw:          tr.Raw,
		Cleaned:      tr.Cleaned,
		AnchorTokIdx: tr.AnchorTokIdx,
		Blocks:       make([]BlockTrace, len(tr.Blocks)),
	}
	for i, b := range tr.Blocks {
		bt := BlockTrace{
			Index:   b.Index,
			Raw:     b.Raw,
			Bracket: b.Bracket,
			Role:    b.Role,
			DotMode: b.DotMode,
			Tokens:  make([]TokenTrace, len(b.Tokens)),
		}
		for j, tok := range b.Tokens {
			bt.Tokens[j] = TokenTrace{
				Index:      tok.Index,
				Text:       tok.Text,
				Kind:       tok.Kind,
				Confidence: tok.Confidence,
				Reason:     tok.Reason,
			}
		}
		out.Blocks[i] = bt
	}
	return out
}
