# AniTitleParser

零正则的本地动漫标题结构化解析 Go 库。采用 **两级词法切分（Block + Token）+ TOML 规则与补丁驱动 + 手写数字状态机 + 区间定位** 实现全字段解析与多语言标题识别。

## 项目结构

```text
.
├── rules.toml       # 内置默认规则与补丁（//go:embed 编译进二进制，开箱即用）
├── rules.go         # TOML 规则加载、目录叠加合并与只读编译
├── metadata.go      # 解析结果结构体 Metadata
├── parser.go        # 对外公开 API（Parse / New / NewWithRules / NewWithPatchDir）
├── tokenizer.go     # 两级词法切分（括号块 + 词元 + protect 原子保护）
├── classify.go      # Pass 1~4 主流程编排
├── match_ep.go      # 季/集/合集/半集/版本状态机
├── match_meta.go    # 分辨率/日期/大小/CRC/中文复合字幕扫描
├── title.go         # 标题区间定位、多语言切分与 override 补丁
├── text.go          # 字符脚本判断与零分配 ASCII 辅助函数
├── parser_test.go   # 主测试集与基准测试
├── mikan_test.go    # Mikan RSS 299 条真实样本回归与基准
├── rules_test.go    # 用户补丁目录加载与叠加测试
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

### 2. 指定用户补丁目录（自动按文件名顺序叠加所有 `*.toml`）

将任意数量的 `.toml` 文件放到指定目录（例如 `./patches/01_groups.toml`、`./patches/02_anime.toml`），用户可随时增删改，无需改动 Go 代码：

```go
// 单协程复用
p, err := anititleparser.NewWithPatchDir("./patches")
if err != nil {
	panic(err)
}
meta := p.Parse(rawTitle)

// 多协程共享同一份只读 Rules
rules, err := anititleparser.LoadRulesDir("./patches")
if err != nil {
	panic(err)
}
// 每个协程使用各自的 Parser 实例，共享 rules
pWorker := anititleparser.NewWithRules(rules)
_ = pWorker.Parse(rawTitle)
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
