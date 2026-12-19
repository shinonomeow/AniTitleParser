package ruleset

import (
	"fmt"
	"sort"
	"strings"
)

// TokenKind 表示词元的语义类别（用于标注与诊断输出）
type TokenKind uint8

const (
	KindUnknown TokenKind = iota
	KindGroup
	KindSeason
	KindEpisode
	KindCollection
	KindVersion
	KindResolution
	KindSource
	KindVideo
	KindAudio
	KindContainer
	KindSubLang
	KindSubType
	KindYear
	KindDate
	KindTag
	KindNoise
)

// String 返回 TokenKind 的可读名称（用于诊断与报错）
func (k TokenKind) String() string {
	switch k {
	case KindGroup:
		return "group"
	case KindSeason:
		return "season"
	case KindEpisode:
		return "episode"
	case KindCollection:
		return "collection"
	case KindVersion:
		return "version"
	case KindResolution:
		return "resolution"
	case KindSource:
		return "source"
	case KindVideo:
		return "video"
	case KindAudio:
		return "audio"
	case KindContainer:
		return "container"
	case KindSubLang:
		return "sub_lang"
	case KindSubType:
		return "sub_type"
	case KindYear:
		return "year"
	case KindDate:
		return "date"
	case KindTag:
		return "tag"
	case KindNoise:
		return "noise"
	default:
		return "unknown"
	}
}

// IsRightAnchor 判断该词元类别是否可作为标题右侧边界锚点
func (k TokenKind) IsRightAnchor() bool {
	switch k {
	case KindEpisode, KindCollection, KindResolution, KindSource,
		KindVideo, KindAudio, KindContainer, KindSubLang, KindSubType,
		KindYear, KindDate, KindTag, KindNoise, KindVersion:
		return true
	default:
		return false
	}
}

// Value 表示一个 (字段类别, 归一化标准值) 对
type Value struct {
	Kind TokenKind
	Norm string
}

// DictEntry 表示编译后的词典条目：一个写法 → 一个或多个 (字段, 标准值)
type DictEntry struct {
	Kind          TokenKind
	Values        []Value
	StrictContext bool // true 表示 weak（仅在括号内或右锚点后整词生效）
}

// 规则分两层：
//   - 通用层：词表（[resolution]/[source]/[video]/[audio]/[container]/[sub_lang]/[sub_type]/[tags]/[combo]）、
//     正则规则（[[season]]/[[episode]]/[[collection]]/[[version]]/[[date]]/[[year]]）、[noise]、[group_hint]、separators
//   - 条件层：[[rule]] 自定义规则，命中 match / contains / regex 时可执行 replace、叠加规则、或用 set 直接修正字段
//
// [[group]] 作为已知字幕组词典（规范名与别名）。

// RuleSpec 一组可独立合并、叠加的规则内容（通用层与 [[rule]] 共用）
type RuleSpec struct {
	Lexicon
	Remove     map[string][]string `toml:"remove"`
	Noise      Noise               `toml:"noise"`
	Season     []PatternDef        `toml:"season"`
	Episode    []PatternDef        `toml:"episode"`
	Collection []PatternDef        `toml:"collection"`
	Version    []PatternDef        `toml:"version"`
	Date       []PatternDef        `toml:"date"`
	Year       []PatternDef        `toml:"year"`
	Separators []string            `toml:"separators"`
}

func (r *RuleSpec) isEmpty() bool {
	for _, name := range fieldNames {
		if len(*r.Lexicon.field(name)) > 0 {
			return false
		}
	}
	return len(r.Lexicon.Combo) == 0 &&
		len(r.Remove) == 0 &&
		len(r.Noise.Block.Exact) == 0 &&
		len(r.Noise.Block.Prefix) == 0 &&
		len(r.Noise.Block.Contains) == 0 &&
		len(r.Noise.Exact.Regex) == 0 &&
		len(r.Noise.Exact.Words) == 0 &&
		len(r.Noise.Weak.Words) == 0 &&
		len(r.Season) == 0 &&
		len(r.Episode) == 0 &&
		len(r.Collection) == 0 &&
		len(r.Version) == 0 &&
		len(r.Date) == 0 &&
		len(r.Year) == 0 &&
		len(r.Separators) == 0
}

// Config 一个或多个规则文件合并后的完整配置
type Config struct {
	RuleSpec
	GroupHint GroupHint     `toml:"group_hint"`
	Groups    []GroupDef    `toml:"group"`
	Rules     []RuleProfile `toml:"rule"`
}

// EntryForms 词条的写法集合（默认 weak，仅显式标记 exact 的写法参与粘连切词）：
//   - 数组简写：TS = [] 或 MyStream = ["ms"]（标准值本身与列表项均为 weak）
//   - 内联表：1080p = { exact = ["1080p", "1920x1080"], weak = ["1080"] }
//   - 布尔简写：AV1 = { exact = true } 或 Netflix = { exact = true, weak = ["nf"] }
type EntryForms struct {
	ExactSelf bool
	Exact     []string
	Weak      []string
}

// UnmarshalTOML 解析词条写法
func (e *EntryForms) UnmarshalTOML(v any) error {
	switch x := v.(type) {
	case []any:
		list, err := toStringSlice(x)
		if err != nil {
			return err
		}
		e.Weak = list
		return nil
	case map[string]any:
		for k, val := range x {
			switch k {
			case "exact":
				if b, ok := val.(bool); ok {
					e.ExactSelf = b
					continue
				}
				raw, ok := val.([]any)
				if !ok {
					return fmt.Errorf("exact must be a boolean or a list of strings")
				}
				list, err := toStringSlice(raw)
				if err != nil {
					return fmt.Errorf("exact: %w", err)
				}
				e.Exact = list
			case "weak":
				raw, ok := val.([]any)
				if !ok {
					return fmt.Errorf("weak must be a list of strings")
				}
				list, err := toStringSlice(raw)
				if err != nil {
					return fmt.Errorf("weak: %w", err)
				}
				e.Weak = list
			default:
				return fmt.Errorf("unknown entry key %q (only exact / weak allowed)", k)
			}
		}
		return nil
	default:
		return fmt.Errorf("entry must be a list or { exact = ..., weak = [...] }")
	}
}

func (e EntryForms) hasExact(form string) bool {
	if e.ExactSelf {
		return true
	}
	for _, x := range e.Exact {
		if strings.EqualFold(x, form) {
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
	Resolution map[string]EntryForms          `toml:"resolution"`
	Source     map[string]EntryForms          `toml:"source"`
	Video      map[string]EntryForms          `toml:"video"`
	Audio      map[string]EntryForms          `toml:"audio"`
	Container  map[string]EntryForms          `toml:"container"`
	SubLang    map[string]EntryForms          `toml:"sub_lang"` // 声明顺序 = 输出排序
	SubType    map[string]EntryForms          `toml:"sub_type"` // 声明顺序 = 优先级（靠前优先）
	Tags       map[string]EntryForms          `toml:"tags"`
	Combo      map[string]map[string][]string `toml:"combo"`

	order map[string][]string
}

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

// Noise 噪声规则：按整块、精确切词、弱词三层划分
type Noise struct {
	Block NoiseBlock `toml:"block"`
	Exact NoiseExact `toml:"exact"`
	Weak  NoiseWeak  `toml:"weak"`
}

// NoiseBlock 整块噪声（括号块命中即整块标为噪声）
type NoiseBlock struct {
	Exact    []string `toml:"exact"`
	Prefix   []string `toml:"prefix"`
	Contains []string `toml:"contains"`
}

// NoiseExact 精确噪声（可在分词阶段直接从粘连文本切出）
type NoiseExact struct {
	Regex []string `toml:"regex"`
	Words []string `toml:"words"`
}

// NoiseWeak 弱噪声（仅在括号内或锚点后整词生效）
type NoiseWeak struct {
	Words []string `toml:"words"`
}

// GroupHint 未收录字幕组的后缀启发式
type GroupHint struct {
	Suffixes []string `toml:"suffixes"`
}

// GroupDef 已知字幕组词典条目
type GroupDef struct {
	Name  string   `toml:"name"`
	Forms []string `toml:"forms"`
}

// ReplaceDef 切块前文本替换规则（from 字面替换与 regex 正则替换二选一）
type ReplaceDef struct {
	From  string `toml:"from"`
	Regex string `toml:"regex"`
	To    string `toml:"to"`
}

// SetSpec 解析完成后直接指定/覆盖结果字段（未设置的字段保持自动解析结果）
type SetSpec struct {
	Title        *string  `toml:"title"`
	TitleZH      *string  `toml:"title_zh"`
	TitleJP      *string  `toml:"title_jp"`
	TitleEN      *string  `toml:"title_en"`
	Season       *int     `toml:"season"`
	Episode      *int     `toml:"episode"`
	EpisodeStart *int     `toml:"episode_start"`
	EpisodeEnd   *int     `toml:"episode_end"`
	Version      *int     `toml:"version"`
	Collection   *bool    `toml:"collection"`
	Groups       []string `toml:"groups"`
	Year         *int     `toml:"year"`
	Resolution   *string  `toml:"resolution"`
	Source       *string  `toml:"source"`
	VideoCodecs  []string `toml:"video_codecs"`
	AudioCodecs  []string `toml:"audio_codecs"`
	Container    *string  `toml:"container"`
	SubLangs     []string `toml:"sub_langs"`
	SubType      *string  `toml:"sub_type"`
	Tags         []string `toml:"tags"`
}

// RuleProfile 条件自定义规则：
//   - 匹配条件：match（括号块名）、contains（包含子串）、regex（标题正则），至少填一项，多项同时存在时取交集
//   - 动作：replace（切块前替换）、RuleSpec（叠加词表/正则/分隔符/噪声/remove）、set（覆盖输出字段）
type RuleProfile struct {
	ID       string       `toml:"id"`
	Match    []string     `toml:"match"`
	Contains []string     `toml:"contains"`
	Regex    string       `toml:"regex"`
	Replace  []ReplaceDef `toml:"replace"`
	Set      SetSpec      `toml:"set"`
	RuleSpec
}

func sortedKeysExcept[V any](m map[string]V, skip map[string]bool) []string {
	var keys []string
	for k := range m {
		if !skip[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}
