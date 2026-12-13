package anititleparser

import (
	"fmt"
	"strconv"
	"strings"
)

// Metadata 存储动漫标题结构化解析结果
type Metadata struct {
	// 标题信息
	Title        string `json:"title"`                   // 主标题（按 TitleZH > TitleJP > TitleEN 选取）
	TitleZH      string `json:"title_zh,omitempty"`      // 中文标题
	TitleJP      string `json:"title_jp,omitempty"`      // 日文标题
	TitleEN      string `json:"title_en,omitempty"`      // 英文/罗马音标题
	EpisodeTitle string `json:"episode_title,omitempty"` // 单集副标题

	// 季度与剧集
	Season       int    `json:"season"`                  // 季数，默认 1
	SeasonRaw    string `json:"season_raw,omitempty"`    // 原始季度文本
	Episode      int    `json:"episode"`                 // 单集集数；合集时为 0
	EpisodeRaw   string `json:"episode_raw,omitempty"`   // 原始集数文本（如 17.5、04v2）
	Point5       bool   `json:"point5,omitempty"`        // 是否为 .5 集（特别篇/总集篇）
	Version      int    `json:"version"`                 // 版本号，默认 1
	Collection   bool   `json:"collection,omitempty"`    // 是否为合集
	EpisodeStart int    `json:"episode_start,omitempty"` // 合集起始集
	EpisodeEnd   int    `json:"episode_end,omitempty"`   // 合集结束集

	// 发布与媒体信息
	Groups      []string `json:"groups,omitempty"`       // 字幕组/压制组列表
	Year        int      `json:"year,omitempty"`         // 年份
	ReleaseDate string   `json:"release_date,omitempty"` // 完整发布日期（如 2023.02.25）
	Resolution  string   `json:"resolution,omitempty"`   // 归一化分辨率（如 1080p、720p、2160p）
	Source      string   `json:"source,omitempty"`       // 归一化来源（如 WebRip、WEB-DL、BDRip）
	VideoCodecs []string `json:"video_codecs,omitempty"` // 归一化视频编码（如 HEVC、10bit、AVC、AV1）
	AudioCodecs []string `json:"audio_codecs,omitempty"` // 归一化音频编码（如 AAC、FLAC、OPUS）
	Container   string   `json:"container,omitempty"`    // 容器格式（如 MP4、MKV）
	SubLangs    []string `json:"sub_langs,omitempty"`    // 归一化字幕语言（按规则表顺序，默认 简/繁/日/英）
	SubType     string   `json:"sub_type,omitempty"`     // 字幕类型（如 内封、外挂、内嵌、双语）
	Tags        []string `json:"tags,omitempty"`         // 附加标签（如 OVA、END、Fin、无修版）
}

// Group 返回以 & 连接的字幕组字符串
func (m Metadata) Group() string {
	return strings.Join(m.Groups, "&")
}

// Sub 返回拼接后的字幕语言字符串（如 "简繁"）
func (m Metadata) Sub() string {
	return strings.Join(m.SubLangs, "")
}

// String 返回可读的元数据摘要
func (m Metadata) String() string {
	var b strings.Builder
	b.Grow(128)
	b.WriteString("Title: ")
	b.WriteString(m.Title)
	b.WriteString(", Season: ")
	b.WriteString(strconv.Itoa(m.Season))
	b.WriteString(", Episode: ")
	b.WriteString(strconv.Itoa(m.Episode))
	if m.Collection {
		b.WriteString(", Collection: true (")
		b.WriteString(strconv.Itoa(m.EpisodeStart))
		b.WriteByte('-')
		b.WriteString(strconv.Itoa(m.EpisodeEnd))
		b.WriteByte(')')
	}
	if m.Version > 1 {
		b.WriteString(", Version: ")
		b.WriteString(strconv.Itoa(m.Version))
	}
	if len(m.Groups) > 0 {
		b.WriteString(", Groups: ")
		b.WriteString(m.Group())
	}
	if m.Resolution != "" {
		b.WriteString(", Resolution: ")
		b.WriteString(m.Resolution)
	}
	if m.Source != "" {
		b.WriteString(", Source: ")
		b.WriteString(m.Source)
	}
	if len(m.SubLangs) > 0 {
		b.WriteString(", Sub: ")
		b.WriteString(m.Sub())
	}
	return b.String()
}

// Trace 记录一次解析的完整可观测诊断轨迹（通过 ParseWithTrace 获取）
type Trace struct {
	Raw          string       `json:"raw"`
	Cleaned      string       `json:"cleaned"`
	AnchorTokIdx int          `json:"anchor_tok_idx"`
	Blocks       []BlockTrace `json:"blocks"`
}

// BlockTrace 记录单个结构块的解析诊断信息
type BlockTrace struct {
	Index   int          `json:"index"`
	Raw     string       `json:"raw"`
	Bracket string       `json:"bracket"`
	Role    string       `json:"role"`
	DotMode bool         `json:"dot_mode"`
	Tokens  []TokenTrace `json:"tokens"`
}

// TokenTrace 记录单个词元的标注与置信度信息
type TokenTrace struct {
	Index      int    `json:"index"`
	Text       string `json:"text"`
	Kind       string `json:"kind"`
	Confidence string `json:"confidence"`
	Reason     string `json:"reason,omitempty"`
	Protected  bool   `json:"protected,omitempty"`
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
