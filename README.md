# AniTitleParser

动漫标题结构化解析 Go 库。规则分为**通用规则**（词表、噪声、集数规则、分隔符，对所有标题生效）与**字幕组自定义规则**（只有集数规则和分隔符两种，识别出该字幕组时叠加），解析器核心只负责切分、查表与消歧。

## 项目架构

```text
.
├── rules/                    # 内置规则（//go:embed）：common.toml 通用规则、groups.toml 已知字幕组、group_profiles.toml 字幕组自定义规则
├── rules.go                  # 规则加载 Option（WithRulesDir / WithRulesFile / WithRulesReader / WithoutDefaults）
├── metadata.go               # 公开结果结构体 Metadata 与诊断轨迹 Trace
├── parser.go                 # 公开解析 API（Parse / ParseWithTrace / New(opts...)）
├── internal/
│   ├── ruleset/              # 规则层：TOML 解析与校验、分层合并、编译、按标题选择字幕组规则
│   ├── lexer/                # 词法与 IR 层：文本规整、统一符号表、Block/Token IR 与字符脚本预计算
│   ├── annotator/            # 标注层：Noise / Group / Media / Episode 独立标注器（只发射带置信度候选）
│   ├── resolver/             # 消歧与归约层：锚点消歧、置信度裁决、多语言标题提取与 Trace
│   └── pipeline/             # 编排层：选规则 → 切分 → 标注 → 消歧 → 选字段与标题
├── parser_test.go            # 单元测试、并发竞态测试、Trace 测试与基准测试
├── mikan_test.go             # Mikan RSS 299 条真实样本回归与基准
├── rules_test.go             # 用户规则目录、字幕组集数规则与分隔符、删除词条与严格校验测试
└── testdata/
    └── mikan_rss_cases.json
```

## 安装

```bash
go get github.com/shinonomeow/AniTitleParser
```

## 使用方式

### 1. 直接使用内置默认规则（并发安全）

```go
package main

import (
	"fmt"

	anititleparser "github.com/shinonomeow/AniTitleParser"
)

func main() {
	meta := anititleparser.Parse("[LoliHouse] 2.5次元的诱惑 / 2.5-jigen no Ririsa - 01 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕]")
	fmt.Printf("Title=%s EN=%s Group=%s S%02dE%02d %s %s\n",
		meta.Title, meta.TitleEN, meta.Group(), meta.Season, meta.Episode, meta.Resolution, meta.Source)
}
```

### 2. 叠加用户规则（递归加载目录下所有 `*.toml`，按路径字典序，后加载的优先）

```go
p, err := anititleparser.New(anititleparser.WithRulesDir("./rules.d"))
if err != nil {
	panic(err)
}
meta := p.Parse(rawTitle)

// 排查解析过程
meta, trace := p.ParseWithTrace(rawTitle)
fmt.Println(trace.String())
```

不加载内置规则：`anititleparser.New(anititleparser.WithoutDefaults(), anititleparser.WithRulesFile("all.toml"))`

### 用户规则示例

规则分两层：**通用规则**（词表、噪声、集数规则、分隔符）和**字幕组自定义规则**。
字幕组自定义规则只有两种：集数规则 `pattern` 与分隔符 `separators`，仅在识别出该字幕组时生效。

```toml
# 顶层键要写在第一个 [表] 之前
separators = [" :: "]          # 通用分隔符：切开词元，并把标题按语种分段

# 通用层：追加 / 修改词条（标准值 = [其他写法...]，大小写不敏感）
[lexicon.source]
MyStream = ["mystream-hd"]

[lexicon]
tagged = ["MyStream"]          # 易误伤标题的短词：只在括号内或集数之后生效
glued  = ["MyStream"]          # 可从连写中切出，如 [MyStream粤语]

# 删除内置词条
[remove]
tags = ["HD"]

# 通用集数规则（正则，命名分组 season / episode / episode_end / version，整词匹配、大小写不敏感）
[[pattern]]
regex = '第(?P<episode>\d+)回'

# 字幕组自定义规则
[[group]]
name       = "我的字幕组"
forms      = ["MySub"]                                     # 识别用的其他写法
pattern    = [{ regex = '数码重映第(?P<episode>\d+)集' }]   # 本组集数规则，优先于通用规则
separators = [" :: "]                                      # 本组额外的分隔符
```

完整语法见 [rules/common.toml](rules/common.toml) 和 [rules/group_profiles.toml](rules/group_profiles.toml)。正则使用 Go 标准库 `regexp`（RE2 语法，不支持反向引用与环视）。

## 测试与基准

```bash
go test -v -race ./...
go test -bench=. -benchmem ./...
go vet ./...
```
