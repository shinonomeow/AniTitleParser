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

// CandidateBag 收集所有标注器产出的候选，通过 sync.Pool 复用
type CandidateBag struct {
	Groups      []GroupCandidate
	Seasons     []SeasonCandidate
	Episodes    []EpisodeCandidate
	Collections []CollectionCandidate
	Versions    []VersionCandidate
	Media       []MediaCandidate
	Contextual  []ContextualEntry
}

// NewCandidateBag 创建预分配容量的 CandidateBag
func NewCandidateBag() *CandidateBag {
	return &CandidateBag{
		Groups:      make([]GroupCandidate, 0, 4),
		Seasons:     make([]SeasonCandidate, 0, 4),
		Episodes:    make([]EpisodeCandidate, 0, 4),
		Collections: make([]CollectionCandidate, 0, 2),
		Versions:    make([]VersionCandidate, 0, 2),
		Media:       make([]MediaCandidate, 0, 16),
		Contextual:  make([]ContextualEntry, 0, 8),
	}
}

// Reset 清空所有切片以供复用
func (b *CandidateBag) Reset() {
	b.Groups = b.Groups[:0]
	b.Seasons = b.Seasons[:0]
	b.Episodes = b.Episodes[:0]
	b.Collections = b.Collections[:0]
	b.Versions = b.Versions[:0]
	b.Media = b.Media[:0]
	b.Contextual = b.Contextual[:0]
}

// AddDictValues 将词典条目的标准值发射为 MediaCandidate
func (b *CandidateBag) AddDictValues(ti, bi int, e ruleset.DictEntry, conf lexer.Confidence, reason string) {
	if e.Kind == ruleset.KindNoise {
		return
	}
	for _, norm := range e.Norms {
		if norm == "" {
			continue
		}
		b.Media = append(b.Media, MediaCandidate{
			Kind:     e.Kind,
			Value:    norm,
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
		EpisodeAnnotator{},
	}
}
