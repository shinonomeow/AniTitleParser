# AniTitleParser

动漫标题结构化解析 Go 库。

设计理念：
- **核心只做基础识别，不堆特殊补丁**：Go 代码只负责括号切块、分隔符与 `exact` 词元切分、词表/正则标注与锚点消歧，不内置面向个别番名或非标排版的启发式补丁。
- **疑难标题通过自定义 TOML 补充**：规则分为**通用层**（对所有标题生效）与**条件层**（`[[rule]]`），支持按字幕组或番剧关键字触发文本预处理 `replace`、叠加专属词表/正则/分隔符，或用 `set` 直接指定字段。

## 项目架构

```text
.
├── rules/                  # 内置默认规则（//go:embed）：media / subtitle / season / episode / noise / groups.toml
├── metadata.go             # 公开结果 Metadata 与诊断轨迹 Trace
├── parser.go               # 公开解析 API（Parser / New / Parse / ParseWithTrace）
├── rules.go                # 规则加载选项（WithRulesDir / WithRulesFile / WithRulesReader / WithoutDefaults）
├── document.go             # 内部文档块 / 词元结构与字符脚本判定
├── tokenize.go             # 预处理、顶层括号切块、分隔符与 exact 词元切分
├── annotate.go             # 无状态标注（噪声、字幕组、词表/日期/年份、季/集正则）
├── resolve.go              # 右锚点消歧、基础纯数字集数与开头组名兜底、字段裁决
├── title.go                # 按分隔符提取多语种标题与 {...} 别名补齐
├── internal/ruleset/       # TOML 规则解析、严格校验、分层合并、编译与 [[rule]] 条件匹配
├── parser_test.go          # 基础解析、边界、并发竞态、Trace 与基准测试
├── mikan_test.go           # Mikan RSS 299 条真实样本回归与基准
└── rules_test.go           # 用户规则目录、疑难番名自定义规则与严格校验测试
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

完全替换内置规则：`anititleparser.New(anititleparser.WithoutDefaults(), anititleparser.WithRulesFile("all.toml"))`

## TOML 规则指南

### 1. 通用规则（全局词表、集数/季度正则、噪声、字幕组）

所有词条与正则统一区分 `weak`（默认，仅在括号内或右锚点后整词生效，不误伤番名）与 `exact`（无歧义，可在分词阶段直接从粘连文本中抠出）：

```toml
# 注意：顶层键（separators）需写在第一个 [表] 之前
separators = [" :: "]

# 词表（[resolution] / [source] / [video] / [audio] / [container] / [sub_lang] / [sub_type] / [tags]）
[source]
TS       = []                                            # 默认 weak
Custom   = ["cst"]                                       # 标准值与别名均为 weak
AniOne   = { exact = true, weak = ["ao"] }               # 标准值本身为 exact，短缩写 ao 为 weak
MyStream = { exact = ["MyStream", "mystream-hd"], weak = ["MS"] }

# 组合词（一个写法映射多个字段，默认 exact）
[combo]
"简繁粤" = { sub_lang = ["简", "繁"], tags = ["粤语"] }

# 删除内置词条
[remove]
tags = ["HD"]

# 季 / 集 / 合集 / 版本正则（[[season]] / [[episode]] / [[collection]] / [[version]]）
# Go RE2 语法，自动整词大小写不敏感匹配；命名分组支持 season / episode / episode_end / version
[[episode]]
id    = "ep_hui"
regex = '第(?P<episode>\d+)回'
exact = true

# 已知字幕组（规范名 + 别名）
[[group]]
name  = "我的字幕组"
forms = ["MySub"]
```

### 2. 条件自定义规则 `[[rule]]`（补充特殊字幕组与问题番名）

每条 `[[rule]]` 由**触发条件**与**规则动作**组成：

- **触发条件**（至少填一项；填多项时需同时满足）：
  - `match = ["字幕组名"]`：括号块精确命中（含 `[A&B]` 联合块拆分，大小写不敏感，最适合按字幕组定制）
  - `contains = ["番名关键字"]`：原标题包含任一子串（大小写不敏感，最适合针对某部番剧定制）
  - `regex = '...'`：原标题命中正则（大小写不敏感）
- **规则动作**（可单独或组合使用）：
  - `replace`：切块前做字面替换（`from`）或正则替换（`regex`），解决标题内嵌 `【】` 或非标括号排版
  - 叠加任意通用规则字段：`separators`、`[rule.source]`、`[rule.remove]`、`[[rule.episode]]`、`[[rule.season]]` 等
  - `set`（或 `[rule.set]`）：解析完成后直接固定指定字段（未指定的字段如每周变化的 `episode` 仍自动解析）

```toml
# 示例 A：番名内含 【...】 干扰括号切块 → 用 replace + set 修复，集数与媒体信息照常解析
[[rule]]
contains = ["用【循环利息】强制收回借出的魔力"]
replace  = [{ from = "【循环利息】", to = "「循环利息」" }]
set      = { title_zh = "用【循环利息】强制收回借出的魔力" }

# 示例 B：非标准季号（如 "碧蓝之海 2 - 04"）→ 直接固定标题与季数，每集集数继续动态提取
[[rule]]
contains = ["GRAND BLUE 碧蓝之海 2"]
[rule.set]
title_zh = "GRAND BLUE 碧蓝之海"
season   = 2

# 示例 C：特定字幕组的特殊排版或集数格式
[[rule]]
match      = ["我的字幕组", "MySub"]
separators = [" :: "]
[[rule.episode]]
regex = '数码重映第(?P<episode>\d+)集'
exact = true

# 示例 D：多方括号双语字幕组（[GM-Team][国漫][中文名][English Name]）→ 正则合并双语块
[[rule]]
match   = ["GM-Team"]
replace = [{ regex = '\[国漫\]\[([^\[\]]+)\]\[([^\[\]]+)\]', to = '[国漫][$1 / $2]' }]

# 示例 E：番名恰好包含媒体关键字冲突 → 仅对该番局部移除该词条
[[rule]]
contains = ["Remux少女"]
[rule.remove]
tags = ["Remux"]
```

内置规则完整示例见 [rules/media.toml](rules/media.toml)、[rules/subtitle.toml](rules/subtitle.toml)、[rules/season.toml](rules/season.toml)、[rules/episode.toml](rules/episode.toml)、[rules/noise.toml](rules/noise.toml) 和 [rules/groups.toml](rules/groups.toml)。

## 测试与基准

```bash
go test -v -race ./...
go test -bench=. -benchmem ./...
go vet ./...
```
