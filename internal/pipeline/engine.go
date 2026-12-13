package pipeline

import (
	"sync"

	"github.com/shinonomeow/AniTitleParser/internal/annotator"
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/resolver"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

type workspace struct {
	doc *lexer.Document
	bag *annotator.CandidateBag
}

// Engine 是无状态、并发安全的解析流水线引擎，通过 sync.Pool 复用单次解析的工作区
type Engine struct {
	rules      *ruleset.Compiled
	annotators []annotator.Annotator
	pool       sync.Pool
}

// New 创建绑定指定编译规则集的 Engine
func New(rules *ruleset.Compiled) *Engine {
	return &Engine{
		rules:      rules,
		annotators: annotator.DefaultPipeline(),
		pool: sync.Pool{
			New: func() any {
				return &workspace{
					doc: lexer.NewDocument(),
					bag: annotator.NewCandidateBag(),
				}
			},
		},
	}
}

// Parse 执行完整解析并返回结构化结果（无 Trace 开销）
func (e *Engine) Parse(raw string) resolver.Result {
	res, _ := e.run(raw, false)
	return res
}

// ParseWithTrace 执行完整解析并返回诊断 Trace
func (e *Engine) ParseWithTrace(raw string) (resolver.Result, resolver.Trace) {
	return e.run(raw, true)
}

func (e *Engine) run(raw string, withTrace bool) (resolver.Result, resolver.Trace) {
	var res resolver.Result

	// Stage 0: 预处理与规整
	s := lexer.CleanInput(raw)
	if s == "" {
		res.Season = 1
		res.Version = 1
		if withTrace {
			return res, resolver.Trace{Raw: raw, Cleaned: "", AnchorTokIdx: -1}
		}
		return res, resolver.Trace{}
	}

	if rw := e.rules.Rewriter(); rw != nil {
		s = rw.Replace(s)
	}

	s, extContainer := lexer.StripExtension(s, e.rules)
	if extContainer != "" {
		res.Container = extContainer
	}

	ws := e.pool.Get().(*workspace)
	defer e.pool.Put(ws)

	ws.doc.Reset(raw, s, withTrace)
	ws.bag.Reset()

	// Stage 1: 两级词法切分与脚本预计算
	lexer.Tokenize(ws.doc, s, e.rules)

	// Stage 2: 独立语义标注器（仅发射带置信度候选）
	for _, ann := range e.annotators {
		ann.Annotate(ws.doc, e.rules, ws.bag)
	}

	// Stage 3: 主锚点定位与上下文弱特征消歧
	anchorIdx, epTitle := resolver.Disambiguate(ws.doc, e.rules, ws.bag)

	// Stage 4: 置信度裁决与标题区间提取
	resolver.Select(e.rules, ws.bag, epTitle, &res)
	resolver.ExtractTitle(ws.doc, &res)

	// Stage 5: 字段覆盖补丁与默认值收尾
	resolver.ApplyOverrides(raw, e.rules, &res)

	if res.Season == 0 {
		res.Season = 1
	}
	if res.Version == 0 {
		res.Version = 1
	}
	if res.Collection {
		res.Episode = 0
	}

	var trace resolver.Trace
	if withTrace {
		trace = resolver.BuildTrace(ws.doc, anchorIdx)
	}
	return res, trace
}
