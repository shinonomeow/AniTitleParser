package annotator

import (
	"github.com/shinonomeow/AniTitleParser/internal/lexer"
	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// GroupCandidate 表示字幕组/压制组候选
type GroupCandidate struct {
	Values   []string
	BlockIdx int
	TokIdx   int
	Conf     lexer.Confidence
	Reason   string
}

// SeasonCandidate 表示季度候选
type SeasonCandidate struct {
	Value    int
	Raw      string
	TokStart int
	TokEnd   int
	Conf     lexer.Confidence
	Reason   string
}

// EpisodeCandidate 表示单集集数候选
type EpisodeCandidate struct {
	Value    int
	Raw      string
	Point5   bool
	Version  int
	Tag      string
	TokIdx   int
	BlockIdx int
	Priority int // 同置信度下的优先级（如弱集数中：'-'引导=3, [num]=2, 尾数字=1）
	Conf     lexer.Confidence
	Reason   string
}

// CollectionCandidate 表示合集范围候选
type CollectionCandidate struct {
	Start  int
	End    int
	Tag    string
	TokIdx int
	Conf   lexer.Confidence
	Reason string
}

// VersionCandidate 表示版本号候选
type VersionCandidate struct {
	Value  int
	TokIdx int
	Conf   lexer.Confidence
	Reason string
}

// MediaCandidate 表示媒体技术参数、日期、年份、字幕、标签等候选
type MediaCandidate struct {
	Kind     ruleset.TokenKind
	Value    string
	Year     int
	TokIdx   int
	BlockIdx int
	Conf     lexer.Confidence
	Reason   string
}

// ContextualEntry 表示待 Zoning 阶段根据锚点位置决定是否激活的 strictContext 词典命中
type ContextualEntry struct {
	TokIdx   int
	BlockIdx int
	Entry    ruleset.DictEntry
}

// CandidateBag 收集所有标注器产出的候选
type CandidateBag struct {
	Groups      []GroupCandidate
	Seasons     []SeasonCandidate
	Episodes    []EpisodeCandidate
	Collections []CollectionCandidate
	Versions    []VersionCandidate
	Media       []MediaCandidate
	Contextual  []ContextualEntry
}

// AddDictValues 将词典条目的标准值发射为 MediaCandidate
func (b *CandidateBag) AddDictValues(ti, bi int, e ruleset.DictEntry, conf lexer.Confidence, reason string) {
	if e.Kind == ruleset.KindNoise {
		return
	}
	for _, v := range e.Values {
		if v.Norm == "" {
			continue
		}
		b.Media = append(b.Media, MediaCandidate{
			Kind:     v.Kind,
			Value:    v.Norm,
			TokIdx:   ti,
			BlockIdx: bi,
			Conf:     conf,
			Reason:   reason,
		})
	}
}

// Annotator 定义统一的语义标注器接口（只标注 Document 与发射候选，不直接修改 Metadata）
type Annotator interface {
	Annotate(doc *lexer.Document, rules *ruleset.Compiled, bag *CandidateBag)
}

// DefaultPipeline 返回标准有序标注器列表
func DefaultPipeline() []Annotator {
	return []Annotator{
		NoiseAnnotator{},
		GroupAnnotator{},
		MediaAnnotator{},
		PatternAnnotator{},
	}
}
