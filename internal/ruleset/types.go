package ruleset

// TokenKind 表示词元的语义类别
type TokenKind uint8

const (
	KindUnknown TokenKind = iota
	KindGroup
	KindSeason
	KindEpisode
	KindCollection
	KindVersion
	KindResolution
	KindSource
	KindVideo
	KindAudio
	KindContainer
	KindSubLang
	KindSubType
	KindYear
	KindDate
	KindTag
	KindNoise
)

// String 返回 TokenKind 的可读名称（用于 Trace 输出）
func (k TokenKind) String() string {
	switch k {
	case KindUnknown:
		return "unknown"
	case KindGroup:
		return "group"
	case KindSeason:
		return "season"
	case KindEpisode:
		return "episode"
	case KindCollection:
		return "collection"
	case KindVersion:
		return "version"
	case KindResolution:
		return "resolution"
	case KindSource:
		return "source"
	case KindVideo:
		return "video"
	case KindAudio:
		return "audio"
	case KindContainer:
		return "container"
	case KindSubLang:
		return "sub_lang"
	case KindSubType:
		return "sub_type"
	case KindYear:
		return "year"
	case KindDate:
		return "date"
	case KindTag:
		return "tag"
	case KindNoise:
		return "noise"
	default:
		return "unknown"
	}
}

// IsRightAnchor 判断该词元类别是否可作为标题右侧锚点
func (k TokenKind) IsRightAnchor() bool {
	switch k {
	case KindEpisode, KindCollection, KindResolution, KindSource,
		KindVideo, KindAudio, KindContainer, KindSubLang, KindSubType,
		KindYear, KindDate, KindTag, KindNoise, KindVersion:
		return true
	default:
		return false
	}
}

// DictEntry 表示编译后的词典条目：一个写法 → 一个或多个 (字段, 标准值)
type DictEntry struct {
	Kind          TokenKind // 主字段（用于词元标注）
	Values        []Value
	StrictContext bool // scope = "tagged"
}

// CompoundPiece 表示中文/混合连写复合标签的原子切片
type CompoundPiece struct {
	Text string
	Kind TokenKind
	Norm string
}
