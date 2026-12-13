package anititleparser

import (
	_ "embed"
	"io"
	"sync"

	"github.com/shinonomeow/AniTitleParser/internal/ruleset"
)

//go:embed rules.toml
var defaultRulesTOML string

// Rules 是编译后的只读规则集（并发安全，可跨协程共享）
type Rules struct {
	compiled *ruleset.Compiled
}

var (
	defaultRulesOnce sync.Once
	defaultRulesInst *Rules
)

// DefaultRules 返回内置默认规则集（单例，并发安全）
func DefaultRules() *Rules {
	defaultRulesOnce.Do(func() {
		compiled, err := ruleset.CompileDefault(defaultRulesTOML)
		if err != nil {
			panic("AniTitleParser: invalid embedded rules.toml: " + err.Error())
		}
		defaultRulesInst = &Rules{compiled: compiled}
	})
	return defaultRulesInst
}

// LoadRulesDir 加载内置默认规则，并按文件名字典序叠加读取 dir 目录下的所有 *.toml 补丁文件。
// 若任意 TOML 文件包含语法错误或未知键名，将直接返回错误。
func LoadRulesDir(dir string) (*Rules, error) {
	compiled, err := ruleset.LoadDir(defaultRulesTOML, dir)
	if err != nil {
		return nil, err
	}
	return &Rules{compiled: compiled}, nil
}

// LoadRulesFiles 加载内置默认规则，并按顺序叠加读取指定的 TOML 补丁文件。
// 若任意 TOML 文件包含语法错误或未知键名，将直接返回错误。
func LoadRulesFiles(paths ...string) (*Rules, error) {
	compiled, err := ruleset.LoadFiles(defaultRulesTOML, paths...)
	if err != nil {
		return nil, err
	}
	return &Rules{compiled: compiled}, nil
}

// LoadRulesReader 加载内置默认规则，并叠加读取单个 TOML 流。
// 若流中包含语法错误或未知键名，将直接返回错误。
func LoadRulesReader(r io.Reader) (*Rules, error) {
	compiled, err := ruleset.LoadReader(defaultRulesTOML, r)
	if err != nil {
		return nil, err
	}
	return &Rules{compiled: compiled}, nil
}
