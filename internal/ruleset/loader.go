package ruleset

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Decode 严格解码 TOML 规则字符串；若存在未知键则直接返回错误
func Decode(src string) (*Config, error) {
	cfg := &Config{}
	md, err := toml.Decode(src, cfg)
	if err != nil {
		return nil, err
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return nil, fmt.Errorf("unknown toml key(s): %s", strings.Join(keys, ", "))
	}
	return cfg, nil
}

// CompileDefault 编译内置默认 TOML 规则
func CompileDefault(defaultTOML string) (*Compiled, error) {
	cfg, err := Decode(defaultTOML)
	if err != nil {
		return nil, err
	}
	return Compile(cfg), nil
}

// LoadDir 加载默认规则并按文件名字典序叠加 dir 目录下的所有 *.toml 补丁文件
func LoadDir(defaultTOML, dir string) (*Compiled, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read patch dir %q: %w", dir, err)
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".toml") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(paths)
	return LoadFiles(defaultTOML, paths...)
}

// LoadFiles 加载默认规则并按顺序叠加指定的 TOML 补丁文件
func LoadFiles(defaultTOML string, paths ...string) (*Compiled, error) {
	cfg, err := Decode(defaultTOML)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read patch file %q: %w", path, err)
		}
		patch, err := Decode(string(data))
		if err != nil {
			return nil, fmt.Errorf("decode patch file %q: %w", path, err)
		}
		Merge(cfg, patch)
	}
	return Compile(cfg), nil
}

// LoadReader 加载默认规则并叠加单个 TOML 流
func LoadReader(defaultTOML string, r io.Reader) (*Compiled, error) {
	cfg, err := Decode(defaultTOML)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	patch, err := Decode(string(data))
	if err != nil {
		return nil, err
	}
	Merge(cfg, patch)
	return Compile(cfg), nil
}

// Merge 将 src 补丁配置叠加合并到 dst
func Merge(dst, src *Config) {
	dst.Group.Values = append(dst.Group.Values, src.Group.Values...)
	dst.Group.Suffixes = append(dst.Group.Suffixes, src.Group.Suffixes...)

	mergeValueAliasSet(&dst.Media.Resolution, &src.Media.Resolution)
	mergeValueAliasSet(&dst.Media.Source, &src.Media.Source)
	mergeValueAliasSet(&dst.Media.Video, &src.Media.Video)
	mergeValueAliasSet(&dst.Media.Audio, &src.Media.Audio)
	mergeValueAliasSet(&dst.Media.Container, &src.Media.Container)

	dst.Media.Subtitle.Langs = mergeStrMap(dst.Media.Subtitle.Langs, src.Media.Subtitle.Langs)
	dst.Media.Subtitle.Expand = mergeStrListMap(dst.Media.Subtitle.Expand, src.Media.Subtitle.Expand)
	dst.Media.Subtitle.Types = append(dst.Media.Subtitle.Types, src.Media.Subtitle.Types...)
	dst.Media.Subtitle.Aliases = mergeStrMap(dst.Media.Subtitle.Aliases, src.Media.Subtitle.Aliases)
	dst.Media.Subtitle.Fillers = append(dst.Media.Subtitle.Fillers, src.Media.Subtitle.Fillers...)
	if len(src.Media.Subtitle.LangOrder) > 0 {
		dst.Media.Subtitle.LangOrder = append([]string(nil), src.Media.Subtitle.LangOrder...)
	}
	dst.Media.Subtitle.TypePriority = mergeIntMap(dst.Media.Subtitle.TypePriority, src.Media.Subtitle.TypePriority)

	mergeValueAliasSet(&dst.Tag, &src.Tag)

	dst.Noise.Exact = append(dst.Noise.Exact, src.Noise.Exact...)
	dst.Noise.Prefixes = append(dst.Noise.Prefixes, src.Noise.Prefixes...)
	dst.Noise.Contains = append(dst.Noise.Contains, src.Noise.Contains...)
	dst.Context.Strict = append(dst.Context.Strict, src.Context.Strict...)

	dst.Patch.Keep = append(dst.Patch.Keep, src.Patch.Keep...)
	dst.Patch.Replace = append(dst.Patch.Replace, src.Patch.Replace...)
	dst.Patch.Override = append(dst.Patch.Override, src.Patch.Override...)
}

func mergeValueAliasSet(dst, src *ValueAliasSet) {
	dst.Values = append(dst.Values, src.Values...)
	dst.Aliases = mergeStrMap(dst.Aliases, src.Aliases)
	dst.Expand = mergeStrListMap(dst.Expand, src.Expand)
}

func mergeStrMap(dst, src map[string]string) map[string]string {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string]string, len(src))
	}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func mergeIntMap(dst, src map[string]int) map[string]int {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string]int, len(src))
	}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func mergeStrListMap(dst, src map[string][]string) map[string][]string {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string][]string, len(src))
	}
	for k, vals := range src {
		dst[k] = append([]string(nil), vals...)
	}
	return dst
}
