package lexer

import "github.com/shinonomeow/AniTitleParser/internal/ruleset"

// BracketKind 表示结构块的括号类型
type BracketKind uint8

const (
	BracketNone   BracketKind = iota // 括号外裸文本
	BracketSquare                    // [] 或 【】
	BracketParen                     // () 或 （）
	BracketBrace                     // {}
)

// String 返回 BracketKind 的可读名称
func (b BracketKind) String() string {
	switch b {
	case BracketSquare:
		return "square"
	case BracketParen:
		return "paren"
	case BracketBrace:
		return "brace"
	default:
		return "plain"
	}
}

// BlockRole 表示结构块的宏观语义角色
type BlockRole uint8

const (
	RoleUnknown BlockRole = iota
	RoleGroup
	RoleTitle
	RoleEpisode
	RoleTech
	RoleAlias // {...} 辅助别名块
	RoleNoise
)

// String 返回 BlockRole 的可读名称
func (r BlockRole) String() string {
	switch r {
	case RoleGroup:
		return "group"
	case RoleTitle:
		return "title"
	case RoleEpisode:
		return "episode"
	case RoleTech:
		return "tech"
	case RoleAlias:
		return "alias"
	case RoleNoise:
		return "noise"
	default:
		return "unknown"
	}
}

// DelimKind 表示词元前置分隔符的归一化语义
type DelimKind uint8

const (
	DelimNone  DelimKind = iota
	DelimSpace           // 空格 / 全角空格 / 制表符
	DelimSep             // 规则中的分隔符（/ | 等），同时切分标题语种段落
	DelimUnder           // _
	DelimDash            // 独立 -
	DelimTilde           // ~
	DelimOther           // + & 以及点分隔风格中的点
)

// Confidence 表示标注与候选的置信度等级
type Confidence uint8

const (
	ConfNone       Confidence = iota
	ConfWeak                  // 位置兜底组名、裸数字集数、孤立数字季号
	ConfContextual            // strictContext 词典词、裸分辨率高度 (1080)
	ConfStrong                // 明确词典词、EP05、第12话、01-12、2nd Season
	ConfExplicit              // 扩展名容器、S01E12、已知字幕组、override
)

// String 返回 Confidence 的可读名称
func (c Confidence) String() string {
	switch c {
	case ConfWeak:
		return "weak"
	case ConfContextual:
		return "contextual"
	case ConfStrong:
		return "strong"
	case ConfExplicit:
		return "explicit"
	default:
		return "none"
	}
}

// Block 表示一级结构块（括号块或括号外裸文本）
type Block struct {
	Raw      string
	Start    int
	End      int
	Bracket  BracketKind
	DotMode  bool // 是否为英文 BT 点分隔风格
	TokStart int
	TokEnd   int
	Role     BlockRole
}

// Enclosed 返回该块是否被括号包裹
func (b Block) Enclosed() bool {
	return b.Bracket != BracketNone
}

// TokenCount 返回该块内的词元数量
func (b Block) TokenCount() int {
	return b.TokEnd - b.TokStart
}

// Token 表示二级词元
type Token struct {
	Text       string
	Start      int
	End        int
	BlockIdx   int
	DelimPrev  DelimKind
	MultiSpace bool
	Script     ScriptInfo
	Kind       ruleset.TokenKind
	Confidence Confidence
	Reason     string // 由哪条规则 / 哪一步打上的标签，用于 Trace
}

// Document 是一次解析的中间表示：原文、切分出的块与词元，以及各阶段写入的标注
type Document struct {
	Raw     string
	Cleaned string
	Blocks  []Block
	Tokens  []Token
}

// NewDocument 创建空的 Document
func NewDocument(raw, cleaned string) *Document {
	return &Document{Raw: raw, Cleaned: cleaned}
}

// BlockTexts 返回所有块的原始文本（供规则选择阶段按识别词匹配）
func (d *Document) BlockTexts() []string {
	out := make([]string, len(d.Blocks))
	for i := range d.Blocks {
		out[i] = d.Blocks[i].Raw
	}
	return out
}

// SetToken 标注单个词元的语义类型、置信度与原因
func (d *Document) SetToken(ti int, kind ruleset.TokenKind, conf Confidence, reason string) {
	tok := &d.Tokens[ti]
	tok.Kind = kind
	tok.Confidence = conf
	tok.Reason = reason
}

// MarkBlock 将整个块标记为指定角色与词元类型
func (d *Document) MarkBlock(bi int, role BlockRole, kind ruleset.TokenKind, conf Confidence, reason string) {
	b := &d.Blocks[bi]
	b.Role = role
	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		d.SetToken(ti, kind, conf, reason)
	}
}

// BlockHasUnknown 判断块内是否仍有未标注词元
func (d *Document) BlockHasUnknown(bi int) bool {
	b := &d.Blocks[bi]
	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		if d.Tokens[ti].Kind == ruleset.KindUnknown {
			return true
		}
	}
	return false
}

// BlockAllKnown 判断块内所有词元是否均已标注（且非空）
func (d *Document) BlockAllKnown(bi int) bool {
	b := &d.Blocks[bi]
	if b.TokEnd <= b.TokStart {
		return false
	}
	for ti := b.TokStart; ti < b.TokEnd; ti++ {
		if d.Tokens[ti].Kind == ruleset.KindUnknown {
			return false
		}
	}
	return true
}
