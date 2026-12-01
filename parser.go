// Package anititleparser 提供零正则的本地动漫标题结构化解析功能，
// 内置默认 TOML 规则并支持从用户补丁目录动态加载叠加自定义 TOML 补丁。
package anititleparser

// Parser 动漫标题解析器（单协程内可复用以减少内存分配）
type Parser struct {
	rules     *Rules
	blocks    []Block
	tokens    []Token
	protSpans []byteSpan
}

// New 使用内置默认规则创建解析器实例
func New() *Parser {
	return NewWithRules(DefaultRules())
}

// NewWithRules 使用指定规则集创建解析器实例（Rules 并发安全，可跨协程共享）
func NewWithRules(rules *Rules) *Parser {
	if rules == nil {
		rules = DefaultRules()
	}
	return &Parser{
		rules:     rules,
		blocks:    make([]Block, 0, 16),
		tokens:    make([]Token, 0, 48),
		protSpans: make([]byteSpan, 0, 4),
	}
}

// NewWithPatchDir 加载内置默认规则，并读取 dir 目录下的所有 *.toml 补丁文件创建解析器
func NewWithPatchDir(dir string) (*Parser, error) {
	rules, err := LoadRulesDir(dir)
	if err != nil {
		return nil, err
	}
	return NewWithRules(rules), nil
}

// Parse 使用默认规则解析单个动漫标题并返回完整元数据（并发安全）
func Parse(title string) *Metadata {
	return New().Parse(title)
}

// Parse 解析单个动漫标题并返回完整元数据
func (p *Parser) Parse(raw string) *Metadata {
	meta := &Metadata{}

	s := cleanInput(raw)
	if s == "" {
		meta.Season = 1
		meta.Version = 1
		return meta
	}

	// 应用预处理替换补丁（[[patches.rewrite]]）
	if p.rules.rewriter != nil {
		s = p.rules.rewriter.Replace(s)
	}

	// 剥离末尾视频扩展名
	s, extContainer := p.stripExtension(s)
	if extContainer != "" {
		meta.Container = extContainer
	}

	// Stage 1: 两级词法切分（Block + Token，尊重 patches.protect）
	p.tokenize(s)

	// Stage 2: Pass 1~4 确定性打标与上下文消歧
	p.classify(s, meta)

	// Stage 3: Pass 5 标题区间提取与多语言切分
	p.extractTitle(s, meta)

	// Stage 4: 应用字段覆盖补丁（[[patches.override]]）
	if len(p.rules.overrides) > 0 {
		p.applyOverrides(raw, meta)
	}

	if meta.Season == 0 {
		meta.Season = 1
	}
	if meta.Version == 0 {
		meta.Version = 1
	}
	if meta.Collection {
		meta.Episode = 0
	}

	return meta
}
