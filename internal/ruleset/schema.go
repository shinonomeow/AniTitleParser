package ruleset

import (
	"fmt"
	"strings"
)

// 规则分两层：
//   - 通用层：[lexicon] / [noise] / [group_hint] / [[pattern]] / separators，对所有标题生效
//   - 条件层：[[rule]] 额外规则，由识别词（match）与和通用层一致的规则内容组成，
//     括号切块命中识别词时叠加到通用层之上
//
// [[group]] 仅作为已知字幕组词典（规范名与别名），与条件规则解耦。
// Config 就是规则文件的 TOML 结构，多个文件按顺序 Merge 成一个。

// RuleSpec 一组可独立合并、叠加的规则内容（通用层与 [[rule]] 共用）
type RuleSpec struct {
	Lexicon Lexicon             `toml:"lexicon"`
	Remove  map[string][]string `toml:"remove"` // 删除已加载的词条：字段名 → 标准值
	Noise   Noise               `toml:"noise"`
	Patterns []PatternDef       `toml:"pattern"`
	// Separators 硬分隔符：切开词元，同时把标题切成不同语种的段落（如 "/"、"|"）
	Separators []string `toml:"separators"`
}

// Config 一个或多个规则文件合并后的完整规则
type Config struct {
	RuleSpec
	GroupHint GroupHint     `toml:"group_hint"`
	Groups    []GroupDef    `toml:"group"`
	Rules     []RuleProfile `toml:"rule"`
}

// EntryForms 词条的写法集合：
//   - 简写：HEVC = ["h265", "x265"]（全部为 exact，标准值本身也算 exact）
//   - 区分确定/不确定：1080p = { exact = ["1080i"], weak = ["1080"] }
//     标准值本身若未出现在 weak 中，默认算 exact；若标准值本身易误伤（如 "简"、"TS"），写进 weak 即可
type EntryForms struct {
	Exact []string
	Weak  []string
}

// UnmarshalTOML 支持数组简写（["a", "b"]）和内联表（{ exact = [...], weak = [...] }）两种写法
func (e *EntryForms) UnmarshalTOML(v any) error {
	switch x := v.(type) {
	case []any:
		list, err := toStringSlice(x)
		if err != nil {
			return err
		}
		e.Exact = list
		return nil
	case map[string]any:
		for k, val := range x {
			raw, ok := val.([]any)
			if !ok {
				return fmt.Errorf("%s must be a list of strings", k)
			}
			list, err := toStringSlice(raw)
			if err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
			switch k {
			case "exact":
				e.Exact = list
			case "weak":
				e.Weak = list
			default:
				return fmt.Errorf("unknown entry key %q (only exact / weak allowed)", k)
			}
		}
		return nil
	default:
		return fmt.Errorf("entry must be a list or { exact = [...], weak = [...] }")
	}
}

func (e EntryForms) hasWeak(form string) bool {
	for _, w := range e.Weak {
		if strings.EqualFold(w, form) {
			return true
		}
	}
	return false
}

func toStringSlice(raw []any) ([]string, error) {
	out := make([]string, len(raw))
	for i, item := range raw {
		s, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("element %d must be a string", i)
		}
		out[i] = s
	}
	return out, nil
}

// Lexicon 词表：每个字段是 标准值 → EntryForms（大小写不敏感）
type Lexicon struct {
	Resolution map[string]EntryForms `toml:"resolution"`
	Source     map[string]EntryForms `toml:"source"`
	Video      map[string]EntryForms `toml:"video"`
	Audio      map[string]EntryForms `toml:"audio"`
	Container  map[string]EntryForms `toml:"container"`
	SubLang    map[string]EntryForms `toml:"sub_lang"` // 声明顺序 = 输出排序
	SubType    map[string]EntryForms `toml:"sub_type"` // 声明顺序 = 优先级（靠前优先）
	Tags       map[string]EntryForms `toml:"tags"`

	// Combo 一个写法对应多个字段的值，如 hevc10 = { video = ["HEVC", "10bit"] }
	Combo map[string]map[string][]string `toml:"combo"`

	order map[string][]string // 各字段标准值的声明顺序（从 TOML 元数据收集）
}

// fieldNames 词表字段（顺序固定），以及对应的词元类型
var fieldNames = []string{"resolution", "source", "video", "audio", "container", "sub_lang", "sub_type", "tags"}

var fieldKinds = map[string]TokenKind{
	"resolution": KindResolution,
	"source":     KindSource,
	"video":      KindVideo,
	"audio":      KindAudio,
	"container":  KindContainer,
	"sub_lang":   KindSubLang,
	"sub_type":   KindSubType,
	"tags":       KindTag,
}

// field 按字段名取词表（返回指针，便于初始化与修改）
func (l *Lexicon) field(name string) *map[string]EntryForms {
	switch name {
	case "resolution":
		return &l.Resolution
	case "source":
		return &l.Source
	case "video":
		return &l.Video
	case "audio":
		return &l.Audio
	case "container":
		return &l.Container
	case "sub_lang":
		return &l.SubLang
	case "sub_type":
		return &l.SubType
	case "tags":
		return &l.Tags
	}
	return nil
}

// values 字段的标准值：先按声明顺序，没有记录顺序的按字典序（保证结果确定）
func (l *Lexicon) values(name string) []string {
	m := *l.field(name)
	var out []string
	seen := map[string]bool{}
	for _, v := range l.order[name] {
		if _, ok := m[v]; ok && !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return append(out, sortedKeysExcept(m, seen)...)
}

// Value 一个 (字段, 标准值) 对
type Value struct {
	Kind TokenKind
	Norm string
}

// Noise 噪声：按作用粒度分为整块丢弃、可精确提取、仅整词弱匹配三层
type Noise struct {
	Block   NoiseBlock   `toml:"block"`
	Extract NoiseExtract `toml:"extract"`
	Weak    NoiseWeak    `toml:"weak"`
}

// NoiseBlock 整块噪声：命中即整块标为噪声，不再细分
type NoiseBlock struct {
	Exact    []string `toml:"exact"`    // 整块等于（大小写不敏感）
	Prefix   []string `toml:"prefix"`   // 整块以此开头
	Contains []string `toml:"contains"` // 整块包含
}

// NoiseExtract 可精确提取的噪声：即使混在文本中也可无歧义切出成独立词元
type NoiseExtract struct {
	Regex []string `toml:"regex"` // 正则（大小写不敏感），优先于字面词提取
	Words []string `toml:"words"` // 字面词（大小写不敏感）
}

// NoiseWeak 弱噪声：不参与切词，只在已切出的独立词元上结合上下文生效
type NoiseWeak struct {
	Words []string `toml:"words"`
}

// GroupHint 识别未收录字幕组的启发式
type GroupHint struct {
	Suffixes []string `toml:"suffixes"`
}

// GroupDef 已知字幕组词典条目（规范名 + 其他写法）
type GroupDef struct {
	Name  string   `toml:"name"`  // 规范名
	Forms []string `toml:"forms"` // 识别用的其他写法
}

// RuleProfile 条件额外规则：当括号切出的块命中 Match 中的任一识别词时，叠加到通用层之上
type RuleProfile struct {
	ID    string   `toml:"id"`    // 可选：多文件合并时按 id 覆盖
	Match []string `toml:"match"` // 识别词（大小写不敏感，匹配括号切出的块及 & 拆分子项）
	RuleSpec
}
