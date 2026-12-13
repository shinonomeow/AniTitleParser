package resolver

import (
	"fmt"
	"strings"

	"github.com/shinonomeow/AniTitleParser/internal/lexer"
)

// Result 是解析流水线的内部完整输出结果
type Result struct {
	Title        string
	TitleZH      string
	TitleJP      string
	TitleEN      string
	EpisodeTitle string

	Season       int
	SeasonRaw    string
	Episode      int
	EpisodeRaw   string
	Point5       bool
	Version      int
	Collection   bool
	EpisodeStart int
	EpisodeEnd   int

	Groups      []string
	Year        int
	ReleaseDate string
	Resolution  string
	Source      string
	VideoCodecs []string
	AudioCodecs []string
	Container   string
	SubLangs    []string
	SubType     string
	Tags        []string
}

// BlockTrace 记录单个结构块的解析诊断信息
type BlockTrace struct {
	Index   int
	Raw     string
	Bracket string
	Role    string
	DotMode bool
	Tokens  []TokenTrace
}

// TokenTrace 记录单个词元的标注与置信度信息
type TokenTrace struct {
	Index      int
	Text       string
	Kind       string
	Confidence string
	Reason     string
	Protected  bool
}

// Trace 记录一次解析的完整可观测诊断轨迹
type Trace struct {
	Raw          string
	Cleaned      string
	AnchorTokIdx int
	Blocks       []BlockTrace
}

// BuildTrace 从 Document 构建只读 Trace 快照
func BuildTrace(doc *lexer.Document, anchorTokIdx int) Trace {
	tr := Trace{
		Raw:          doc.Raw,
		Cleaned:      doc.Cleaned,
		AnchorTokIdx: anchorTokIdx,
		Blocks:       make([]BlockTrace, len(doc.Blocks)),
	}
	for bi, b := range doc.Blocks {
		bt := BlockTrace{
			Index:   bi,
			Raw:     b.Raw,
			Bracket: b.Bracket.String(),
			Role:    b.Role.String(),
			DotMode: b.DotMode,
			Tokens:  make([]TokenTrace, 0, b.TokenCount()),
		}
		for ti := b.TokStart; ti < b.TokEnd; ti++ {
			tok := doc.Tokens[ti]
			bt.Tokens = append(bt.Tokens, TokenTrace{
				Index:      ti,
				Text:       tok.Text,
				Kind:       tok.Kind.String(),
				Confidence: tok.Confidence.String(),
				Reason:     tok.Reason,
				Protected:  tok.Protected,
			})
		}
		tr.Blocks[bi] = bt
	}
	return tr
}

// String 格式化输出可读的解析诊断轨迹
func (t Trace) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Raw: %q\nCleaned: %q\nAnchorTokIdx: %d\n", t.Raw, t.Cleaned, t.AnchorTokIdx)
	for _, blk := range t.Blocks {
		fmt.Fprintf(&b, "  Block[%d] (%s, role=%s, dot=%v): %q\n", blk.Index, blk.Bracket, blk.Role, blk.DotMode, blk.Raw)
		for _, tok := range blk.Tokens {
			fmt.Fprintf(&b, "    Tok[%d] %q -> kind=%s conf=%s reason=%s protected=%v\n",
				tok.Index, tok.Text, tok.Kind, tok.Confidence, tok.Reason, tok.Protected)
		}
	}
	return b.String()
}
