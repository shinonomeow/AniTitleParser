package pipeline

import (
	"github.com/shinonomeow/AniTitleParser/internal/annotator"
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/resolver"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// Engine 串联整个解析流程。Engine 本身只读，可并发使用。
type Engine struct {
	rules      *ruleset.Ruleset
	annotators []annotator.Annotator
}

// New 创建绑定指定规则集的 Engine
func New(rules *ruleset.Ruleset) *Engine {
	return &Engine{rules: rules, annotators: annotator.DefaultPipeline()}
}

// Parse 解析一条标题
func (e *Engine) Parse(raw string) resolver.Result {
	res, _ := e.ParseWithTrace(raw)
	return res
}

// ParseWithTrace 解析一条标题，并返回每个块、每个词元的标注过程
func (e *Engine) ParseWithTrace(raw string) (resolver.Result, resolver.Trace) {
	res := resolver.Result{Season: 1, Version: 1}
	s := lexer.CleanInput(raw)
	if s == "" {
		return res, resolver.Trace{Raw: raw, AnchorTokIdx: -1}
	}
	res.Season, res.Version = 0, 0

	// 1. 选择规则：通用层 + 命中的字幕组规则
	rules := e.rules.Select(s)
	s, res.Container = lexer.StripExtension(s, rules)

	// 2. 切分为块与词元
	doc := lexer.NewDocument(raw, s)
	lexer.Tokenize(doc, s, rules)

	// 3. 各标注器给词元打标签、产出候选
	bag := &annotator.CandidateBag{}
	for _, ann := range e.annotators {
		ann.Annotate(doc, rules, bag)
	}

	// 4. 消歧：定位主锚点、激活 tagged 词、推断弱集数
	anchor := resolver.Disambiguate(doc, bag)

	// 5. 从候选中选出各字段，提取标题
	resolver.Select(rules, bag, &res)
	resolver.ExtractTitle(doc, rules, &res)

	if res.Season == 0 {
		res.Season = 1
	}
	if res.Version == 0 {
		res.Version = 1
	}
	if res.Collection {
		res.Episode = 0
	}
	return res, resolver.BuildTrace(doc, anchor)
}
