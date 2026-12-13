# AniTitleParser

零正则的本地动漫标题结构化解析 Go 库。采用 **预处理规整 → Document IR 词法切分 → 无副作用候选标注 → 区域上下文消歧（Zoning）→ 置信度裁决** 分层流水线架构，内置 TOML 默认规则并支持严格校验的补丁叠加。

## 项目架构

```text
.
├── rules.toml                # 内置默认规则与补丁（//go:embed 编译进二进制，开箱即用）
├── rules.go                  # 公开规则加载 API（DefaultRules / LoadRulesDir / LoadRulesFiles / LoadRulesReader）
├── metadata.go               # 公开结果结构体 Metadata 与诊断轨迹 Trace
├── parser.go                 # 公开解析 API（Parse / ParseWithTrace / New / NewWithRules / NewWithPatchDir）
├── internal/
│   ├── ruleset/              # 规则层：TOML Schema、严格校验解码、叠加合并、只读编译与零分配查表
│   ├── lexer/                # 词法与 IR 层：文本规整、统一符号表、Block/Token IR 与字符脚本预计算
│   ├── annotator/            # 标注层：Noise / Group / Media / Episode 独立标注器（只发射带置信度候选）
│   ├── resolver/             # 消歧与归约层：Zoning 锚点消歧、置信度裁决、多语言标题提取、Override 与 Trace
│   └── pipeline/             # 编排层：串联解析流水线并通过 sync.Pool 复用执行上下文（无状态并发安全）
├── parser_test.go            # 单元测试、并发竞态测试、Trace 测试与基准测试
├── mikan_test.go             # Mikan RSS 299 条真实样本回归与基准
├── rules_test.go             # 用户补丁目录加载、叠加与严格校验测试
└── testdata/
    └── mikan_rss_cases.json
```

## 安装

```bash
go get github.com/shinonomeow/AniTitleParser
```

## 使用方式

### 1. 直接使用内置默认规则（并发安全，内部池化复用）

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

### 2. 指定用户补丁目录（按文件名顺序叠加所有 `*.toml`，严格校验未知键）

`Parser` 实例本身无状态且完全并发安全，可直接跨多协程共享：

```go
p, err := anititleparser.NewWithPatchDir("./patches")
if err != nil {
	panic(err)
}
meta := p.Parse(rawTitle)

// 需要排查解析过程时，使用 ParseWithTrace 输出完整 Block/Token 标注轨迹
meta, trace := p.ParseWithTrace(rawTitle)
fmt.Println(trace.String())
```

### 用户补丁文件示例（`./patches/custom.toml`）

```toml
# 1. 新增字幕组
[group]
values = ["我的字幕组"]

# 2. 新增媒体词典（统一使用 values + aliases，aliases 方向恒为 别名 = "标准值"）
[media.source]
values  = ["MyStream"]
aliases = { "mystream-hd" = "MyStream" }

# 3. 轻量补丁（keep / replace / override）
[patch]
keep = [
  "某部含特殊符号★的番名",
]

[[patch.replace]]
from = "[非标前缀]"
to   = ""

[[patch.override]]
when     = ["某个奇葩野生标题关键字"]
title_zh = "规范中文番名"
season   = 2
```

## 测试与基准

```bash
go test -v -race ./...
go test -bench=. -benchmem ./...
go vet ./...
```
