package ruleset

// Config 表示 TOML 规则文件的顶层结构
type Config struct {
	Group   GroupConfig   `toml:"group"`
	Media   MediaConfig   `toml:"media"`
	Tag     ValueAliasSet `toml:"tag"`
	Noise   NoiseConfig   `toml:"noise"`
	Context ContextConfig `toml:"context"`
	Patch   PatchConfig   `toml:"patch"`
}

// GroupConfig 字幕组/压制组规则配置
type GroupConfig struct {
	Values   []string `toml:"values"`
	Suffixes []string `toml:"suffixes"`
}

// ValueAliasSet 统一词典配置：Values 为标准名，Aliases 为 别名 -> 标准名，Expand 为复合展开
type ValueAliasSet struct {
	Values  []string            `toml:"values"`
	Aliases map[string]string   `toml:"aliases"`
	Expand  map[string][]string `toml:"expand"`
}

// MediaConfig 媒体技术参数配置
type MediaConfig struct {
	Resolution ValueAliasSet  `toml:"resolution"`
	Source     ValueAliasSet  `toml:"source"`
	Video      ValueAliasSet  `toml:"video"`
	Audio      ValueAliasSet  `toml:"audio"`
	Container  ValueAliasSet  `toml:"container"`
	Subtitle   SubtitleConfig `toml:"subtitle"`
}

// SubtitleConfig 字幕语言、类型与复合词配置
type SubtitleConfig struct {
	Langs        map[string]string   `toml:"langs"`
	Expand       map[string][]string `toml:"expand"`
	Types        []string            `toml:"types"`
	Aliases      map[string]string   `toml:"aliases"`
	Fillers      []string            `toml:"fillers"`
	LangOrder    []string            `toml:"lang_order"`
	TypePriority map[string]int      `toml:"type_priority"`
}

// NoiseConfig 噪声词与噪声块配置
type NoiseConfig struct {
	Exact    []string `toml:"exact"`
	Prefixes []string `toml:"prefixes"`
	Contains []string `toml:"contains"`
}

// ContextConfig 上下文约束配置
type ContextConfig struct {
	Strict []string `toml:"strict"`
}

// PatchConfig 声明式补丁配置
type PatchConfig struct {
	Keep     []string        `toml:"keep"`
	Replace  []ReplacePatch  `toml:"replace"`
	Override []OverridePatch `toml:"override"`
}

// ReplacePatch 定义预处理阶段的字面量替换补丁
type ReplacePatch struct {
	From string `toml:"from"`
	To   string `toml:"to"`
}

// OverridePatch 定义命中关键字后的字段覆盖补丁
type OverridePatch struct {
	When       []string `toml:"when"`
	Title      string   `toml:"title"`
	TitleZH    string   `toml:"title_zh"`
	TitleJP    string   `toml:"title_jp"`
	TitleEN    string   `toml:"title_en"`
	Group      string   `toml:"group"`
	Season     int      `toml:"season"`
	Episode    int      `toml:"episode"`
	Resolution string   `toml:"resolution"`
	Source     string   `toml:"source"`
}
