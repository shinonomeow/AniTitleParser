package anititleparser

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name             string
		content          string
		wantGroup        string
		wantTitle        string
		wantTitleZH      string
		wantTitleJP      string
		wantTitleEN      string
		wantEpTitle      string
		wantRes          string
		wantSource       string
		wantContainer    string
		wantEp           int
		wantPoint5       bool
		wantSeason       int
		wantSub          string
		wantSubType      string
		wantYear         int
		wantCollection   bool
		wantVersion      int
		wantEpisodeStart int
		wantEpisodeEnd   int
		wantVideoCodecs  []string
		wantAudioCodecs  []string
	}{
		{
			name:          "幻樱字幕组 - 古见同学",
			content:       "【幻樱字幕组】【4月新番】【古见同学有交流障碍症 第二季 Komi-san wa, Komyushou Desu. S02】【22】【GB_MP4】【1920X1080】",
			wantGroup:     "幻樱字幕组",
			wantTitle:     "古见同学有交流障碍症",
			wantTitleZH:   "古见同学有交流障碍症",
			wantTitleEN:   "Komi-san wa, Komyushou Desu.",
			wantRes:       "1080p",
			wantContainer: "MP4",
			wantEp:        22,
			wantSeason:    2,
			wantSub:       "简",
		},
		{
			name:            "百冬练习组&LoliHouse - BanG Dream",
			content:         "[百冬练习组&LoliHouse] BanG Dream! 少女乐团派对！☆PICO FEVER！ / Garupa Pico: Fever! - 26 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕][END] [101.69 MB]",
			wantGroup:       "百冬练习组&LoliHouse",
			wantTitle:       "BanG Dream! 少女乐团派对！☆PICO FEVER！",
			wantTitleZH:     "BanG Dream! 少女乐团派对！☆PICO FEVER！",
			wantTitleEN:     "Garupa Pico: Fever!",
			wantRes:         "1080p",
			wantSource:      "WebRip",
			wantEp:          26,
			wantSeason:      1,
			wantSub:         "简繁",
			wantSubType:     "内封",
			wantVideoCodecs: []string{"HEVC", "10bit"},
			wantAudioCodecs: []string{"AAC"},
		},
		{
			name:        "喵萌奶茶屋 - 夏日重现",
			content:     "【喵萌奶茶屋】★04月新番★[夏日重现/Summer Time Rendering][11][1080p][繁日双语][招募翻译]",
			wantGroup:   "喵萌奶茶屋",
			wantTitle:   "夏日重现",
			wantTitleZH: "夏日重现",
			wantTitleEN: "Summer Time Rendering",
			wantRes:     "1080p",
			wantEp:      11,
			wantSeason:  1,
			wantSub:     "繁日",
			wantSubType: "双语",
		},
		{
			name:            "Lilith-Raws - 天使",
			content:         "[Lilith-Raws] 关于我在无意间被隔壁的天使变成废柴这件事 / Otonari no Tenshi-sama - 09 [Baha][WEB-DL][1080p][AVC AAC][CHT][MP4]",
			wantGroup:       "Lilith-Raws",
			wantTitle:       "关于我在无意间被隔壁的天使变成废柴这件事",
			wantTitleZH:     "关于我在无意间被隔壁的天使变成废柴这件事",
			wantTitleEN:     "Otonari no Tenshi-sama",
			wantRes:         "1080p",
			wantSource:      "Baha",
			wantContainer:   "MP4",
			wantEp:          9,
			wantSeason:      1,
			wantSub:         "繁",
			wantVideoCodecs: []string{"AVC"},
			wantAudioCodecs: []string{"AAC"},
		},
		{
			name:            "梦蓝字幕组 - 哆啦A梦",
			content:         "[梦蓝字幕组]New Doraemon 哆啦A梦新番[747][2023.02.25][AVC][1080P][GB_JP][MP4]",
			wantGroup:       "梦蓝字幕组",
			wantTitle:       "哆啦A梦新番",
			wantTitleZH:     "哆啦A梦新番",
			wantTitleEN:     "New Doraemon",
			wantRes:         "1080p",
			wantContainer:   "MP4",
			wantEp:          747,
			wantSeason:      1,
			wantYear:        2023,
			wantSub:         "简日",
			wantVideoCodecs: []string{"AVC"},
		},
		{
			name:            "织梦字幕组 - 尼尔",
			content:         "[织梦字幕组][尼尔：机械纪元 NieR Automata Ver1.1a][02集][1080P][AVC][简日双语]",
			wantGroup:       "织梦字幕组",
			wantTitle:       "尼尔：机械纪元",
			wantTitleZH:     "尼尔：机械纪元",
			wantTitleEN:     "NieR Automata Ver1.1a",
			wantRes:         "1080p",
			wantEp:          2,
			wantSeason:      1,
			wantSub:         "简日",
			wantSubType:     "双语",
			wantVideoCodecs: []string{"AVC"},
		},
		{
			name:        "MagicStar - 假面骑士",
			content:     "[MagicStar] 假面骑士Geats / 仮面ライダーギーツ EP33 [WEBDL] [1080p] [TTFC]【生】",
			wantGroup:   "MagicStar",
			wantTitle:   "假面骑士Geats",
			wantTitleZH: "假面骑士Geats",
			wantTitleJP: "仮面ライダーギーツ",
			wantRes:     "1080p",
			wantSource:  "WEB-DL",
			wantEp:      33,
			wantSeason:  1,
		},
		{
			name:          "极影字幕社 - 天国大魔境",
			content:       "【极影字幕社】★4月新番 天国大魔境 Tengoku Daimakyou 第05话 GB 720P MP4（字幕社招人内详）",
			wantGroup:     "极影字幕社",
			wantTitle:     "天国大魔境",
			wantTitleZH:   "天国大魔境",
			wantTitleEN:   "Tengoku Daimakyou",
			wantRes:       "720p",
			wantContainer: "MP4",
			wantEp:        5,
			wantSeason:    1,
			wantSub:       "简",
		},
		{
			name:        "喵萌奶茶屋 - 银砂糖师",
			content:     "【喵萌奶茶屋】★07月新番★[银砂糖师与黑妖精 ~ Sugar Apple Fairy Tale ~][13][1080p][简日双语][招募翻译]",
			wantGroup:   "喵萌奶茶屋",
			wantTitle:   "银砂糖师与黑妖精",
			wantTitleZH: "银砂糖师与黑妖精",
			wantTitleEN: "Sugar Apple Fairy Tale",
			wantRes:     "1080p",
			wantEp:      13,
			wantSeason:  1,
			wantSub:     "简日",
		},
		{
			name:          "ANi - 16bit",
			content:       "[ANi]  16bit 的感动 ANOTHER LAYER - 02 [1080P][Baha][WEB-DL][AAC AVC][CHT][MP4]",
			wantGroup:     "ANi",
			wantTitle:     "16bit 的感动 ANOTHER LAYER",
			wantTitleZH:   "16bit 的感动 ANOTHER LAYER",
			wantRes:       "1080p",
			wantSource:    "Baha",
			wantContainer: "MP4",
			wantEp:        2,
			wantSeason:    1,
			wantSub:       "繁",
		},
		{
			name:            "Billion Meta Lab - 终末列车",
			content:         "[Billion Meta Lab] 终末列车寻往何方 Shuumatsu Torein Dokoe Iku [12][1080][HEVC 10bit][简繁日内封][END]",
			wantGroup:       "Billion Meta Lab",
			wantTitle:       "终末列车寻往何方",
			wantTitleZH:     "终末列车寻往何方",
			wantTitleEN:     "Shuumatsu Torein Dokoe Iku",
			wantRes:         "1080p",
			wantEp:          12,
			wantSeason:      1,
			wantSub:         "简繁日",
			wantSubType:     "内封",
			wantVideoCodecs: []string{"HEVC", "10bit"},
		},
		{
			name:          "超超超超超喜欢你 - 第二季",
			content:       "【1月】超超超超超喜欢你的100个女朋友 第二季 07.mp4",
			wantGroup:     "",
			wantTitle:     "超超超超超喜欢你的100个女朋友",
			wantTitleZH:   "超超超超超喜欢你的100个女朋友",
			wantContainer: "MP4",
			wantEp:        7,
			wantSeason:    2,
		},
		{
			name:        "LoliHouse - 2.5次元",
			content:     "[LoliHouse] 2.5次元的诱惑 / 2.5-jigen no Ririsa - 01 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕][609.59 MB]",
			wantGroup:   "LoliHouse",
			wantTitle:   "2.5次元的诱惑",
			wantTitleZH: "2.5次元的诱惑",
			wantTitleEN: "2.5-jigen no Ririsa",
			wantRes:     "1080p",
			wantSource:  "WebRip",
			wantEp:      1,
			wantSeason:  1,
			wantSub:     "简繁",
			wantSubType: "内封",
		},
		{
			name:             "桜都字幕组 - 摇曳露营合集",
			content:          "[桜都字幕组&7³ACG] 摇曳露营 第3季/ゆるキャン△ SEASON3/Yuru Camp S03 | 01-12+New Anime 01-03 [简繁字幕] BDrip 1080p AV1 OPUS 2.0 [复制磁连]",
			wantGroup:        "桜都字幕组&7³ACG",
			wantTitle:        "摇曳露营",
			wantTitleZH:      "摇曳露营",
			wantTitleJP:      "ゆるキャン△",
			wantTitleEN:      "Yuru Camp",
			wantRes:          "1080p",
			wantSource:       "BDRip",
			wantSeason:       3,
			wantSub:          "简繁",
			wantEp:           0,
			wantCollection:   true,
			wantEpisodeStart: 1,
			wantEpisodeEnd:   12,
			wantVideoCodecs:  []string{"AV1"},
			wantAudioCodecs:  []string{"OPUS"},
		},
		{
			name:        "ANi - 碧蓝之海2",
			content:     "[ANi] Grand Blue Dreaming /  GRAND BLUE 碧蓝之海 2 - 04 [1080P][Baha][WEB-DL][AAC AVC][CHT][MP4]",
			wantGroup:   "ANi",
			wantTitle:   "GRAND BLUE 碧蓝之海",
			wantTitleZH: "GRAND BLUE 碧蓝之海",
			wantTitleEN: "Grand Blue Dreaming",
			wantRes:     "1080p",
			wantSeason:  2,
			wantEp:      4,
			wantSub:     "繁",
		},
		{
			name:        "萌樱字幕组 - 碧蓝之海第二季",
			content:     "[萌樱字幕组][简日双语][碧蓝之海][第二季][06][Webrip][1080p][简繁日内封]",
			wantGroup:   "萌樱字幕组",
			wantTitle:   "碧蓝之海",
			wantTitleZH: "碧蓝之海",
			wantSeason:  2,
			wantEp:      6,
			wantRes:     "1080p",
			wantSource:  "WebRip",
			wantSub:     "简繁日",
			wantSubType: "内封",
		},
		{
			name:          "银色子弹字幕组 - 柯南",
			content:       "[银色子弹字幕组][名侦探柯南][第1071集 工藤优作的推理秀（前篇）][简日双语MP4][1080P]",
			wantGroup:     "银色子弹字幕组",
			wantTitle:     "名侦探柯南",
			wantTitleZH:   "名侦探柯南",
			wantEpTitle:   "工藤优作的推理秀（前篇）",
			wantRes:       "1080p",
			wantContainer: "MP4",
			wantEp:        1071,
			wantSeason:    1,
			wantSub:       "简日",
		},
		{
			name:            "全遮版 - NUKITASHI",
			content:         "[全遮版&修正版&无修版] NUKITASHI住在拔作岛上的我该如何是好？ - EP06 [简／繁] (1080p&720p H.264 AAC SRTx2) {住在拔作岛上的我该如何是好？ | ぬきたし THE ANIMATION} [复制磁连]",
			wantGroup:       "",
			wantTitle:       "NUKITASHI住在拔作岛上的我该如何是好？",
			wantTitleZH:     "NUKITASHI住在拔作岛上的我该如何是好？",
			wantTitleJP:     "ぬきたし THE ANIMATION",
			wantRes:         "1080p",
			wantEp:          6,
			wantSeason:      1,
			wantSub:         "简繁",
			wantSubType:     "SRT",
			wantVideoCodecs: []string{"AVC"},
			wantAudioCodecs: []string{"AAC"},
		},
		{
			name:          "DMG - FAIRY_TAIL",
			content:       "[DMG][FAIRY_TAIL - 100_YEARS_QUEST][08][1080P][GB].mp4",
			wantGroup:     "DMG",
			wantTitle:     "FAIRY_TAIL - 100_YEARS_QUEST",
			wantTitleEN:   "FAIRY_TAIL - 100_YEARS_QUEST",
			wantRes:       "1080p",
			wantContainer: "MP4",
			wantEp:        8,
			wantSeason:    1,
			wantSub:       "简",
		},
		{
			name:            "YMDR - 哥布林杀手",
			content:         "[YMDR][哥布林杀手][Goblin Slayer][2018][02][1080p][AVC][JAP][BIG5][MP4-AAC][繁中] [复制磁连]",
			wantGroup:       "YMDR",
			wantTitle:       "哥布林杀手",
			wantTitleZH:     "哥布林杀手",
			wantTitleEN:     "Goblin Slayer",
			wantRes:         "1080p",
			wantContainer:   "MP4",
			wantYear:        2018,
			wantEp:          2,
			wantSeason:      1,
			wantSub:         "繁日",
			wantVideoCodecs: []string{"AVC"},
			wantAudioCodecs: []string{"AAC"},
		},
		{
			name:        "安達與島村",
			content:     "【安達與島村】【第二話】【1080P】【繁體中文】【AVC】",
			wantGroup:   "",
			wantTitle:   "安達與島村",
			wantTitleZH: "安達與島村",
			wantRes:     "1080p",
			wantEp:      2,
			wantSeason:  1,
			wantSub:     "繁",
		},
		{
			name:           "喵萌Production&LoliHouse - U149 v2版本",
			content:        "[喵萌Production&LoliHouse] 偶像大师 灰姑娘女孩 U149 / THE IDOLM@STER CINDERELLA GIRLS U149 - 04v2 [WebRip 1080p HEVC-10bit AAC][简繁日内封字幕]",
			wantGroup:      "喵萌Production&LoliHouse",
			wantTitle:      "偶像大师 灰姑娘女孩 U149",
			wantTitleZH:    "偶像大师 灰姑娘女孩 U149",
			wantTitleEN:    "THE IDOLM@STER CINDERELLA GIRLS U149",
			wantRes:        "1080p",
			wantSource:     "WebRip",
			wantEp:         4,
			wantSeason:     1,
			wantSub:        "简繁日",
			wantCollection: false,
			wantVersion:    2,
		},
		// ============ 合集测试用例 ============
		{
			name:             "安達與島村 - 第01-02話合集",
			content:          "【安達與島村】【第01-02話】【1080P】【繁體中文】【AVC】",
			wantGroup:        "",
			wantTitle:        "安達與島村",
			wantTitleZH:      "安達與島村",
			wantRes:          "1080p",
			wantEp:           0,
			wantSeason:       1,
			wantSub:          "繁",
			wantCollection:   true,
			wantEpisodeStart: 1,
			wantEpisodeEnd:   2,
		},
		{
			name:             "从零开始的异世界生活 - 34-35合集",
			content:          "[从零开始的异世界生活 第二季_Re Zero S2][34-35][繁体][720P][MP4]",
			wantGroup:        "",
			wantTitle:        "从零开始的异世界生活",
			wantTitleZH:      "从零开始的异世界生活",
			wantTitleEN:      "Re Zero",
			wantRes:          "720p",
			wantContainer:    "MP4",
			wantSeason:       2,
			wantEp:           0,
			wantSub:          "繁",
			wantCollection:   true,
			wantEpisodeStart: 34,
			wantEpisodeEnd:   35,
		},
		{
			name:             "Strike The Blood IV - OVA 05-06合集",
			content:          "[Strike The Blood IV][OVA][05-06][1080P][GB][MP4]",
			wantGroup:        "",
			wantTitle:        "Strike The Blood",
			wantTitleEN:      "Strike The Blood",
			wantRes:          "1080p",
			wantContainer:    "MP4",
			wantEp:           0,
			wantSub:          "简",
			wantCollection:   true,
			wantSeason:       4,
			wantEpisodeStart: 5,
			wantEpisodeEnd:   6,
		},
		{
			name:             "银河英雄传说 - 全110话",
			content:          "[Legend of the Galactic Heroes 银河英雄传说][全110话+外传+剧场版][MKV][外挂繁中]",
			wantGroup:        "",
			wantTitle:        "银河英雄传说",
			wantTitleZH:      "银河英雄传说",
			wantTitleEN:      "Legend of the Galactic Heroes",
			wantContainer:    "MKV",
			wantEp:           0,
			wantSeason:       1,
			wantSub:          "繁",
			wantSubType:      "外挂",
			wantCollection:   true,
			wantEpisodeStart: 1,
			wantEpisodeEnd:   110,
		},
		{
			name:             "幻樱字幕组 - 青梅竹马 01~12合集",
			content:          "【幻樱字幕组】【青梅竹马绝对不会输的恋爱喜剧 Osamake】【01~12】【BIG5_MP4】【1280X720】【合集】",
			wantGroup:        "幻樱字幕组",
			wantTitle:        "青梅竹马绝对不会输的恋爱喜剧",
			wantTitleZH:      "青梅竹马绝对不会输的恋爱喜剧",
			wantTitleEN:      "Osamake",
			wantRes:          "720p",
			wantContainer:    "MP4",
			wantEp:           0,
			wantSeason:       1,
			wantSub:          "繁",
			wantCollection:   true,
			wantEpisodeStart: 1,
			wantEpisodeEnd:   12,
		},
		{
			name:             "喵萌奶茶屋 - Vivy 01-13END合集",
			content:          "【喵萌奶茶屋】★04月新番★[Vivy -Fluorite Eye's Song-][01-13END][720p][简体][招募翻译校对]",
			wantGroup:        "喵萌奶茶屋",
			wantTitle:        "Vivy -Fluorite Eye's Song-",
			wantTitleEN:      "Vivy -Fluorite Eye's Song-",
			wantRes:          "720p",
			wantEp:           0,
			wantSeason:       1,
			wantSub:          "简",
			wantCollection:   true,
			wantEpisodeStart: 1,
			wantEpisodeEnd:   13,
		},
		{
			name:             "DBD-Raws - 龙珠Z 75-107合集",
			content:          "[DBD-Raws][龙珠Z 30周年纪念版/Dragonball Z 30th Anniversary Collection/ドラゴンボール Z][S3][75-107+特典映像][1080P][BDRip][HEVC-10bit][THD+AC3][MKV]",
			wantGroup:        "DBD-Raws",
			wantTitle:        "龙珠Z 30周年纪念版",
			wantTitleZH:      "龙珠Z 30周年纪念版",
			wantTitleEN:      "Dragonball Z 30th Anniversary Collection",
			wantTitleJP:      "ドラゴンボール Z",
			wantRes:          "1080p",
			wantSource:       "BDRip",
			wantContainer:    "MKV",
			wantSeason:       3,
			wantEp:           0,
			wantCollection:   true,
			wantEpisodeStart: 75,
			wantEpisodeEnd:   107,
			wantVideoCodecs:  []string{"HEVC", "10bit"},
			wantAudioCodecs:  []string{"TrueHD", "AC3"},
		},
		// ============ 半集 & 欧美/BT 扩展测试用例 ============
		{
			name:             "LoliHouse - 2.5次元合集（非半集）",
			content:          "[LoliHouse] 2.5次元的诱惑 / 2.5-jigen no Ririsa [01-24 合集][WebRip 1080p HEVC-10bit AAC][简繁内封字幕][Fin] [复制磁连]",
			wantGroup:        "LoliHouse",
			wantTitle:        "2.5次元的诱惑",
			wantTitleZH:      "2.5次元的诱惑",
			wantTitleEN:      "2.5-jigen no Ririsa",
			wantRes:          "1080p",
			wantSource:       "WebRip",
			wantEp:           0,
			wantPoint5:       false,
			wantSeason:       1,
			wantCollection:   true,
			wantEpisodeStart: 1,
			wantEpisodeEnd:   24,
		},
		{
			name:        "LoliHouse - 史莱姆 17.5 半集",
			content:     "[LoliHouse] 关于我转生变成史莱姆这档事 第三季 / Tensei Shitara Slime Datta Ken 3rd Season - 17.5(65.5) [WebRip 1080p HEVC-10bit AAC][简繁内封字幕] [复制磁连]",
			wantGroup:   "LoliHouse",
			wantTitle:   "关于我转生变成史莱姆这档事",
			wantTitleZH: "关于我转生变成史莱姆这档事",
			wantTitleEN: "Tensei Shitara Slime Datta Ken",
			wantRes:     "1080p",
			wantSource:  "WebRip",
			wantEp:      17,
			wantPoint5:  true,
			wantSeason:  3,
			wantSub:     "简繁",
		},
		{
			name:          "SubsPlease - 葬送的芙莉莲（含 CRC32）",
			content:       "[SubsPlease] Sousou no Frieren - 28 (1080p) [A1B2C3D4].mkv",
			wantGroup:     "SubsPlease",
			wantTitle:     "Sousou no Frieren",
			wantTitleEN:   "Sousou no Frieren",
			wantRes:       "1080p",
			wantContainer: "MKV",
			wantEp:        28,
			wantSeason:    1,
		},
		{
			name:            "英文 BT 点分隔发布",
			content:         "Sousou.no.Frieren.S01E28.1080p.WEB-DL.AAC.H.264-VARYG.mkv",
			wantGroup:       "VARYG",
			wantTitle:       "Sousou no Frieren",
			wantTitleEN:     "Sousou no Frieren",
			wantRes:         "1080p",
			wantSource:      "WEB-DL",
			wantContainer:   "MKV",
			wantEp:          28,
			wantSeason:      1,
			wantVideoCodecs: []string{"AVC"},
			wantAudioCodecs: []string{"AAC"},
		},
		{
			name:            "VCB-Studio - Ma10p 压制",
			content:         "[VCB-Studio] Steins;Gate [05][Ma10p_1080p][x265_flac].mkv",
			wantGroup:       "VCB-Studio",
			wantTitle:       "Steins;Gate",
			wantTitleEN:     "Steins;Gate",
			wantRes:         "1080p",
			wantContainer:   "MKV",
			wantEp:          5,
			wantSeason:      1,
			wantVideoCodecs: []string{"10bit", "HEVC"},
			wantAudioCodecs: []string{"FLAC"},
		},
		{
			name:          "Erai-raws - 咒术回战第二季",
			content:       "[Erai-raws] Jujutsu Kaisen 2nd Season - 23 [1080p][Multiple Subtitle].mkv",
			wantGroup:     "Erai-raws",
			wantTitle:     "Jujutsu Kaisen",
			wantTitleEN:   "Jujutsu Kaisen",
			wantRes:       "1080p",
			wantContainer: "MKV",
			wantEp:        23,
			wantSeason:    2,
		},
		{
			name:          "进击的巨人 第四季 Part 2",
			content:       "进击的巨人 第四季 Part 2 第12话.mp4",
			wantGroup:     "",
			wantTitle:     "进击的巨人",
			wantTitleZH:   "进击的巨人",
			wantContainer: "MP4",
			wantEp:        12,
			wantSeason:    4,
		},
	}

	reusable := New()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := reusable.Parse(tt.content)
			if info == nil {
				t.Fatal("parser returned nil")
			}

			if info.Group() != tt.wantGroup {
				t.Errorf("Group = %q, want %q", info.Group(), tt.wantGroup)
			}
			if tt.wantTitle != "" && info.Title != tt.wantTitle {
				t.Errorf("Title = %q, want %q", info.Title, tt.wantTitle)
			}
			if tt.wantTitleZH != "" && info.TitleZH != tt.wantTitleZH {
				t.Errorf("TitleZH = %q, want %q", info.TitleZH, tt.wantTitleZH)
			}
			if tt.wantTitleJP != "" && info.TitleJP != tt.wantTitleJP {
				t.Errorf("TitleJP = %q, want %q", info.TitleJP, tt.wantTitleJP)
			}
			if tt.wantTitleEN != "" && info.TitleEN != tt.wantTitleEN {
				t.Errorf("TitleEN = %q, want %q", info.TitleEN, tt.wantTitleEN)
			}
			if tt.wantEpTitle != "" && info.EpisodeTitle != tt.wantEpTitle {
				t.Errorf("EpisodeTitle = %q, want %q", info.EpisodeTitle, tt.wantEpTitle)
			}
			if tt.wantRes != "" && info.Resolution != tt.wantRes {
				t.Errorf("Resolution = %q, want %q", info.Resolution, tt.wantRes)
			}
			if tt.wantSource != "" && info.Source != tt.wantSource {
				t.Errorf("Source = %q, want %q", info.Source, tt.wantSource)
			}
			if tt.wantContainer != "" && info.Container != tt.wantContainer {
				t.Errorf("Container = %q, want %q", info.Container, tt.wantContainer)
			}
			if info.Episode != tt.wantEp {
				t.Errorf("Episode = %d, want %d", info.Episode, tt.wantEp)
			}
			if info.Point5 != tt.wantPoint5 {
				t.Errorf("Point5 = %v, want %v", info.Point5, tt.wantPoint5)
			}
			if tt.wantSeason != 0 && info.Season != tt.wantSeason {
				t.Errorf("Season = %d, want %d", info.Season, tt.wantSeason)
			}
			if tt.wantSub != "" && info.Sub() != tt.wantSub {
				t.Errorf("Sub = %q, want %q", info.Sub(), tt.wantSub)
			}
			if tt.wantSubType != "" && info.SubType != tt.wantSubType {
				t.Errorf("SubType = %q, want %q", info.SubType, tt.wantSubType)
			}
			if tt.wantYear != 0 && info.Year != tt.wantYear {
				t.Errorf("Year = %d, want %d", info.Year, tt.wantYear)
			}
			if info.Collection != tt.wantCollection {
				t.Errorf("Collection = %v, want %v", info.Collection, tt.wantCollection)
			}
			if tt.wantVersion != 0 && info.Version != tt.wantVersion {
				t.Errorf("Version = %d, want %d", info.Version, tt.wantVersion)
			}
			if tt.wantEpisodeStart != 0 && info.EpisodeStart != tt.wantEpisodeStart {
				t.Errorf("EpisodeStart = %d, want %d", info.EpisodeStart, tt.wantEpisodeStart)
			}
			if tt.wantEpisodeEnd != 0 && info.EpisodeEnd != tt.wantEpisodeEnd {
				t.Errorf("EpisodeEnd = %d, want %d", info.EpisodeEnd, tt.wantEpisodeEnd)
			}
			if len(tt.wantVideoCodecs) > 0 && !reflect.DeepEqual(info.VideoCodecs, tt.wantVideoCodecs) {
				t.Errorf("VideoCodecs = %v, want %v", info.VideoCodecs, tt.wantVideoCodecs)
			}
			if len(tt.wantAudioCodecs) > 0 && !reflect.DeepEqual(info.AudioCodecs, tt.wantAudioCodecs) {
				t.Errorf("AudioCodecs = %v, want %v", info.AudioCodecs, tt.wantAudioCodecs)
			}
		})
	}
}

func TestEdgeCases(t *testing.T) {
	if got := Parse(""); got.Season != 1 || got.Version != 1 || got.Title != "" {
		t.Errorf("empty input unexpected: %+v", got)
	}
	if got := Parse("   \n\t  "); got.Season != 1 || got.Version != 1 || got.Title != "" {
		t.Errorf("whitespace input unexpected: %+v", got)
	}
	// 未闭合括号不 panic
	if got := Parse("[LoliHouse 进击的巨人 - 01"); got.Title == "" {
		t.Errorf("unclosed bracket unexpected: %+v", got)
	}
	// 多段连字符技术词（WEB-DL-1080p / HEVC-10bit-AAC）
	mMulti := Parse("[LoliHouse] 葬送的芙莉莲 - 01 [WEB-DL-1080p HEVC-10bit-AAC]")
	if mMulti.Source != "WEB-DL" || mMulti.Resolution != "1080p" ||
		!reflect.DeepEqual(mMulti.VideoCodecs, []string{"HEVC", "10bit"}) ||
		!reflect.DeepEqual(mMulti.AudioCodecs, []string{"AAC"}) {
		t.Errorf("multi-hyphen tech unexpected: %+v", mMulti)
	}
	// 通用复合标签无需 replace 补丁即可解析 [TVB粤语] / [ViuTV粤语]
	mTVB := Parse("[TVB粤语] 名侦探柯南 第十二话 [1080p]")
	if mTVB.Source != "TVB" || mTVB.Episode != 12 || !reflect.DeepEqual(mTVB.Tags, []string{"粤语"}) {
		t.Errorf("compound source+tag unexpected: %+v", mTVB)
	}
	// 连续多个修饰圆括号跨块双语标题
	mParen := Parse("[LoliHouse] 某部新番(2024)(无修版) / Some Anime - 03 [1080p]")
	if mParen.TitleZH != "某部新番" || mParen.TitleEN != "Some Anime" || mParen.Year != 2024 || mParen.Episode != 3 {
		t.Errorf("multi-paren bilingual unexpected: %+v", mParen)
	}
	// AniBT 真实样本：逗号分隔编码 + 点号平台来源 + ADN/EN/Pre-Air
	mGecko := Parse("[Gecko] 正能量企鹅 / Koupen-chan - S01E88 (コウペンちゃん; Koupen Chan) [ABEMA.WEB-DL 1080P AVC, AAC][C867FB54]")
	if mGecko.Group() != "Gecko" || mGecko.Title != "正能量企鹅" || mGecko.TitleEN != "Koupen-chan" ||
		mGecko.Season != 1 || mGecko.Episode != 88 || mGecko.Source != "ABEMA" || mGecko.Resolution != "1080p" ||
		!reflect.DeepEqual(mGecko.VideoCodecs, []string{"AVC"}) || !reflect.DeepEqual(mGecko.AudioCodecs, []string{"AAC"}) {
		t.Errorf("anibt gecko unexpected: %+v", mGecko)
	}
	mToons := Parse("[ToonsHub] 女友的朋友 / My Girlfriend's Friend - 10v2 [UNCENSORED ADN][1080P][EN][MKV]")
	if mToons.Group() != "ToonsHub" || mToons.Episode != 10 || mToons.Version != 2 ||
		mToons.Source != "ADN" || mToons.Container != "MKV" || mToons.Sub() != "英" {
		t.Errorf("anibt toonshub unexpected: %+v", mToons)
	}
}

func TestParseWithTrace(t *testing.T) {
	meta, tr := ParseWithTrace("[LoliHouse] 2.5次元的诱惑 / 2.5-jigen no Ririsa - 01 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕]")
	if meta.Title != "2.5次元的诱惑" || meta.Episode != 1 {
		t.Fatalf("unexpected meta: %+v", meta)
	}
	if tr == nil || len(tr.Blocks) == 0 || tr.AnchorTokIdx < 0 {
		t.Fatalf("unexpected trace: %+v", tr)
	}
	dump := tr.String()
	if !strings.Contains(dump, "known_group") || !strings.Contains(dump, "weak_ep_dash") {
		t.Errorf("trace missing expected reasons:\n%s", dump)
	}
}

func TestParserConcurrentSafety(t *testing.T) {
	p := New()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				title := benchTitles[(id+i)%len(benchTitles)]
				m := p.Parse(title)
				if m.Title == "" {
					t.Errorf("empty title for %q", title)
				}
			}
		}(g)
	}
	wg.Wait()
}

func ExampleParse() {
	meta := Parse("[LoliHouse] 2.5次元的诱惑 / 2.5-jigen no Ririsa - 01 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕]")
	fmt.Printf("%s | %s | S%02dE%02d | %s\n", meta.Group(), meta.Title, meta.Season, meta.Episode, meta.Resolution)
	// Output:
	// LoliHouse | 2.5次元的诱惑 | S01E01 | 1080p
}

var benchTitles = []string{
	"【幻樱字幕组】【4月新番】【古见同学有交流障碍症 第二季 Komi-san wa, Komyushou Desu. S02】【22】【GB_MP4】【1920X1080】",
	"[LoliHouse] 2.5次元的诱惑 / 2.5-jigen no Ririsa - 01 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕][609.59 MB]",
	"[桜都字幕组&7³ACG] 摇曳露营 第3季/ゆるキャン△ SEASON3/Yuru Camp S03 | 01-12+New Anime 01-03 [简繁字幕] BDrip 1080p AV1 OPUS 2.0 [复制磁连]",
	"[Lilith-Raws] 关于我在无意间被隔壁的天使变成废柴这件事 / Otonari no Tenshi-sama - 09 [Baha][WEB-DL][1080p][AVC AAC][CHT][MP4]",
	"[DBD-Raws][龙珠Z 30周年纪念版/Dragonball Z 30th Anniversary Collection/ドラゴンボール Z][S3][75-107+特典映像][1080P][BDRip][HEVC-10bit][THD+AC3][MKV]",
}

func BenchmarkParse(b *testing.B) {
	p := New()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = p.Parse(benchTitles[i%len(benchTitles)])
	}
}
