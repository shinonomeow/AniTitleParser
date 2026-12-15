package anititleparser

import (
	"embed"
	"io"
	"io/fs"
	"sort"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

// 内置规则（编译进二进制）：rules/ 下全部 *.toml，按文件名字典序加载
//
//go:embed rules/*.toml
var builtinRules embed.FS

// Option 配置解析器使用的规则
type Option func(*options) error

type options struct {
	noDefaults bool
	sources    []ruleset.Source
}

// WithoutDefaults 不加载内置规则，完全使用用户规则
func WithoutDefaults() Option {
	return func(o *options) error {
		o.noDefaults = true
		return nil
	}
}

// WithRulesDir 递归加载目录下全部 *.toml（按路径字典序，后加载的优先）
func WithRulesDir(dir string) Option {
	return func(o *options) error {
		srcs, err := ruleset.ReadDir(dir)
		if err != nil {
			return err
		}
		o.sources = append(o.sources, srcs...)
		return nil
	}
}

// WithRulesFile 按顺序加载指定规则文件
func WithRulesFile(paths ...string) Option {
	return func(o *options) error {
		srcs, err := ruleset.ReadFiles(paths...)
		if err != nil {
			return err
		}
		o.sources = append(o.sources, srcs...)
		return nil
	}
}

// WithRulesReader 从流中加载规则，name 用于报错定位
func WithRulesReader(name string, r io.Reader) Option {
	return func(o *options) error {
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		o.sources = append(o.sources, ruleset.Source{Name: name, Data: string(data)})
		return nil
	}
}

func buildRuleset(opts []Option) (*ruleset.Ruleset, error) {
	var o options
	for _, opt := range opts {
		if err := opt(&o); err != nil {
			return nil, err
		}
	}
	var sources []ruleset.Source
	if !o.noDefaults {
		sources = builtinSources()
	}
	sources = append(sources, o.sources...)
	cfg, err := ruleset.Load(sources)
	if err != nil {
		return nil, err
	}
	return ruleset.New(cfg)
}

func builtinSources() []ruleset.Source {
	names, err := fs.Glob(builtinRules, "rules/*.toml")
	if err != nil {
		panic("AniTitleParser: " + err.Error())
	}
	sort.Strings(names)
	out := make([]ruleset.Source, 0, len(names))
	for _, n := range names {
		data, err := builtinRules.ReadFile(n)
		if err != nil {
			panic("AniTitleParser: " + err.Error())
		}
		out = append(out, ruleset.Source{Name: "builtin:" + n, Data: string(data)})
	}
	return out
}
