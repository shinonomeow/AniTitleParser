package ruleset

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Source 一个待加载的规则来源
type Source struct {
	Name string // 用于报错定位（文件路径或自定义名）
	Data string
}

// Load 按顺序解析并合并多个规则来源（后加载的优先）
func Load(sources []Source) (*Config, error) {
	cfg := &Config{}
	for _, src := range sources {
		part, err := Decode(src.Name, src.Data)
		if err != nil {
			return nil, err
		}
		Merge(cfg, part)
	}
	return cfg, nil
}

// ReadDir 递归读取目录下全部 *.toml，按路径字典序返回
func ReadDir(dir string) ([]Source, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".toml") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read rules dir %q: %w", dir, err)
	}
	sort.Strings(paths)
	return ReadFiles(paths...)
}

// ReadFiles 按给定顺序读取规则文件
func ReadFiles(paths ...string) ([]Source, error) {
	var out []Source
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read rules file %q: %w", p, err)
		}
		out = append(out, Source{Name: p, Data: string(data)})
	}
	return out, nil
}

// Decode 严格解析单个规则文件：出现未知键直接报错
func Decode(name, data string) (*Config, error) {
	cfg := &Config{}
	md, err := toml.Decode(data, cfg)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		var names []string
		for _, k := range keys {
			names = append(names, k.String())
		}
		return nil, fmt.Errorf("%s: unknown key(s): %s", name, strings.Join(names, ", "))
	}
	if err := validate(cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	// 记录 [lexicon.<字段>] 里标准值的书写顺序（Go 的 map 不保留顺序）
	cfg.Lexicon.order = map[string][]string{}
	for _, k := range md.Keys() {
		if len(k) == 3 && k[0] == "lexicon" {
			cfg.Lexicon.order[k[1]] = append(cfg.Lexicon.order[k[1]], k[2])
		}
	}
	return cfg, nil
}

func validate(cfg *Config) error {
	if err := validateRemove("remove", cfg.Remove); err != nil {
		return err
	}
	for i, g := range cfg.Groups {
		if strings.TrimSpace(g.Name) == "" {
			return fmt.Errorf("group[%d]: missing name", i)
		}
	}
	for i, rp := range cfg.Rules {
		if len(rp.Match) == 0 {
			return fmt.Errorf("rule[%d]: missing match", i)
		}
		for j, m := range rp.Match {
			if strings.TrimSpace(m) == "" {
				return fmt.Errorf("rule[%d].match[%d]: empty term", i, j)
			}
		}
		if err := validateRemove(fmt.Sprintf("rule[%d].remove", i), rp.Remove); err != nil {
			return err
		}
	}
	return nil
}

func validateRemove(prefix string, remove map[string][]string) error {
	for field := range remove {
		if _, ok := fieldKinds[field]; !ok && field != "combo" {
			return fmt.Errorf("%s: unknown field %q", prefix, field)
		}
	}
	return nil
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
