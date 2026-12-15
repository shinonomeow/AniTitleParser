package ruleset

// 规则分两层：
//   - 通用层：[lexicon] / [noise] / [group_hint] / [[pattern]] / separators，对所有标题生效
//   - 自定义层：[[group]] 字幕组规则，只有两种内容——集数规则（pattern）和分隔符（separators），
//     识别出该字幕组时叠加到通用层之上
//
// Config 就是规则文件的 TOML 结构，多个文件按顺序 Merge 成一个。

// Config 一个或多个规则文件合并后的完整规则
type Config struct {
	Lexicon   Lexicon             `toml:"lexicon"`
	Remove    map[string][]string `toml:"remove"` // 删除已加载的词条：字段名 → 标准值
	Noise     Noise               `toml:"noise"`
	GroupHint GroupHint           `toml:"group_hint"`
	Patterns  []PatternDef        `toml:"pattern"`
	// Separators 硬分隔符：切开词元，同时把标题切成不同语种的段落（如 "/"、"|"）
	Separators []string       `toml:"separators"`
	Groups     []GroupProfile `toml:"group"`
}

// Lexicon 词表：每个字段是 标准值 → 其他写法（标准值本身也算一个写法，大小写不敏感）
type Lexicon struct {
	Resolution map[string][]string `toml:"resolution"`
	Source     map[string][]string `toml:"source"`
	Video      map[string][]string `toml:"video"`
	Audio      map[string][]string `toml:"audio"`
	Container  map[string][]string `toml:"container"`
	SubLang    map[string][]string `toml:"sub_lang"` // 声明顺序 = 输出排序
	SubType    map[string][]string `toml:"sub_type"` // 声明顺序 = 优先级（靠前优先）
	Tags       map[string][]string `toml:"tags"`

	// Combo 一个写法对应多个字段的值，如 hevc10 = { video = ["HEVC", "10bit"] }
	Combo map[string]map[string][]string `toml:"combo"`

	// Tagged 易误伤标题的短词：只在括号内或集数/技术词之后才生效
	Tagged []string `toml:"tagged"`
	// Glued 能从无分隔连写中切出来的词，如 [简繁内封] 里的 简、繁、内封
	Glued []string `toml:"glued"`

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
func (l *Lexicon) field(name string) *map[string][]string {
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

// Noise 噪声：命中即丢弃
type Noise struct {
	Exact    []string `toml:"exact"`    // 整块 / 整词等于
	Prefix   []string `toml:"prefix"`   // 以此开头
	Contains []string `toml:"contains"` // 包含
	Fillers  []string `toml:"fillers"`  // 连写中可忽略的填充字（如 "字幕"、"语"）
	Regex    []string `toml:"regex"`    // 整块 / 整词匹配的正则（大小写不敏感），如放送季 "★10月新番★"、文件大小
}

// GroupHint 识别未收录字幕组的启发式
type GroupHint struct {
	Suffixes []string `toml:"suffixes"`
}

// GroupProfile 字幕组规则：识别出该字幕组时叠加生效
type GroupProfile struct {
	Name       string       `toml:"name"`       // 规范名
	Forms      []string     `toml:"forms"`      // 识别用的其他写法
	Patterns   []PatternDef `toml:"pattern"`    // 本组专属集数规则，优先于通用规则
	Separators []string     `toml:"separators"` // 本组额外的分隔符
}

// HasOverlay 是否带有需要叠加到通用层的内容（只有名字的组不需要单独编译）
func (g *GroupProfile) HasOverlay() bool {
	return len(g.Patterns) > 0 || len(g.Separators) > 0
}
