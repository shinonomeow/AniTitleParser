# AniTitleParser

动漫标题结构化解析 Go 库。规则分为**通用规则**（词表、噪声、集数规则、分隔符，对所有标题生效）与**条件额外规则**（`[[rule]]`，由识别词与和通用层相同的规则组成，括号切块命中识别词时叠加），解析器核心只负责切分、查表与消歧。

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

规则分两层：**通用规则**（词表、噪声、集数规则、分隔符）和**条件额外规则**（`[[rule]]`）。
条件额外规则由识别词 `match` 与和通用层一致的规则内容组成，括号切块命中识别词时自动叠加到通用层之上。

```toml
# 顶层键要写在第一个 [表] 之前
separators = [" :: "]          # 通用分隔符：切开词元，并把标题按语种分段

# 通用层：追加 / 修改词条（全确定直接写数组；有易误伤短词时用 { exact, weak } 区分）
[lexicon.source]
MyStream = { exact = ["mystream-hd"], weak = ["MS"] }

# 删除内置词条
[remove]
tags = ["HD"]

# 通用集数规则（正则，命名分组 season / episode / episode_end / version，整词匹配、大小写不敏感）
[[pattern]]
regex = '第(?P<episode>\d+)回'

# 已知字幕组词典（仅用于组名识别与归一化）
[[group]]
name  = "我的字幕组"
forms = ["MySub"]

# 条件额外规则（识别词命中括号切出的块时叠加，语法与通用层一致）
[[rule]]
match      = ["我的字幕组", "MySub"]
separators = [" :: "]

[[rule.pattern]]
regex   = '数码重映第(?P<episode>\d+)集'
extract = true
```

完整语法见 [rules/common.toml](rules/common.toml) 和 [rules/group_profiles.toml](rules/group_profiles.toml)。正则使用 Go 标准库 `regexp`（RE2 语法，不支持反向引用与环视）。

## 测试与基准

```bash
go test -v -race ./...
go test -bench=. -benchmem ./...
go vet ./...
```
