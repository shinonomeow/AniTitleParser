package anititleparser

import (
	"encoding/json"
	"flag"
	"os"
	"reflect"
	"testing"
)

var updateMikan = flag.Bool("update", false, "update testdata/mikan_rss_cases.json")

type mikanCase struct {
	Raw  string   `json:"raw"`
	Meta Metadata `json:"meta"`
}

func loadMikanCases(t testing.TB) []mikanCase {
	t.Helper()
	b, err := os.ReadFile("testdata/mikan_rss_cases.json")
	if err != nil {
		t.Fatalf("read testdata/mikan_rss_cases.json: %v", err)
	}
	var cases []mikanCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatalf("unmarshal mikan cases: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("mikan_rss_cases.json is empty")
	}
	return cases
}

// TestParseMikanRSS 对来自 mikanani.me/RSS/Classic（3 页共 299 条去重真实标题）做全字段回归测试
func TestParseMikanRSS(t *testing.T) {
	cases := loadMikanCases(t)
	p := mustNew(t)

	if *updateMikan {
		for i := range cases {
			cases[i].Meta = *p.Parse(cases[i].Raw)
		}
		out, err := json.MarshalIndent(cases, "", "  ")
		if err != nil {
			t.Fatalf("marshal mikan cases: %v", err)
		}
		if err := os.WriteFile("testdata/mikan_rss_cases.json", append(out, '\n'), 0o644); err != nil {
			t.Fatalf("write testdata/mikan_rss_cases.json: %v", err)
		}
		return
	}

	for i, tc := range cases {
		got := p.Parse(tc.Raw)
		if !reflect.DeepEqual(*got, tc.Meta) {
			t.Errorf("case[%d] %q\ngot:  %+v\nwant: %+v", i, tc.Raw, *got, tc.Meta)
		}
	}
}

// TestMikanTrickyCases 针对 Mikan 真实抓取样本中发现的典型疑难边界用例做显式断言
func TestMikanTrickyCases(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantGroup   string
		wantTitle   string
		wantTitleJP string
		wantTitleEN string
		wantSeason  int
		wantEp      int
		wantRes     string
		wantSource  string
		wantSub     string
	}{
		{
			name:        "标题含分数斜杠 1/2",
			raw:         "【喵萌奶茶屋】★10月新番★[乱马 1/2 2024年版 / Ranma ½ / Ranma 1/2 (2024)][33][1080p][繁日双语]",
			wantGroup:   "喵萌奶茶屋",
			wantTitle:   "乱马 1/2 2024年版",
			wantTitleEN: "Ranma ½",
			wantEp:      33,
			wantRes:     "1080p",
			wantSub:     "繁日",
		},
		{
			name:        "标题内含星号 ★",
			raw:         "[黒ネズミたち] 魔法★探险家 / Magical★Explorer - 10 (CR 1920x1080 AVC AAC MKV)",
			wantGroup:   "黒ネズミたち",
			wantTitle:   "魔法★探险家",
			wantTitleEN: "Magical★Explorer",
			wantEp:      10,
			wantRes:     "1080p",
			wantSource:  "CR",
		},
		{
			name:       "标题内含中文方头括号 【...】（基础模式仅识别结构，完整番名通过自定义规则补充）",
			raw:        "[LoliHouse] 用【循环利息】强制收回借出的魔力 / Kashita Maryoku wa Revo Barai de Kyousei Choushuu - 09 [WebRip 1080p HEVC-10bit AAC][简繁内封字幕]",
			wantGroup:  "LoliHouse",
			wantTitle:  "用",
			wantEp:     9,
			wantRes:    "1080p",
			wantSource: "WebRip",
			wantSub:    "简繁",
		},
		{
			name:        "前缀搬运 + 多语重复集数 + Unicode竖线",
			raw:         "[搬运][Erai-raws] 罗梅莉亚战记 09|ロメリア戦记 09❘Romelia War Chronicle 09(1080P 繁简中字 多国字幕)",
			wantGroup:   "Erai-raws",
			wantTitle:   "罗梅莉亚战记",
			wantTitleJP: "ロメリア戦记",
			wantTitleEN: "Romelia War Chronicle",
			wantEp:      9,
			wantRes:     "1080p",
		},
		{
			name:        "多语竖线前无空格粘连重复集数",
			raw:         "[搬运][Erai-raws]最强出涸らし王子の暗跃帝位争い12❘最强废渣王子暗中活跃于帝位之争12 1080P 繁简中字 多国字幕",
			wantGroup:   "Erai-raws",
			wantTitle:   "最强废渣王子暗中活跃于帝位之争",
			wantTitleJP: "最强出涸らし王子の暗跃帝位争い",
			wantEp:      12,
			wantRes:     "1080p",
		},
		{
			name:        "英文序数 Second Season 后接 - 21",
			raw:         "[黒ネズミたち] 钻石王牌 act2 第二季 / Diamond no Ace: Act II Second Season - 21 (CR 1920x1080 AVC AAC MKV)",
			wantGroup:   "黒ネズミたち",
			wantTitle:   "钻石王牌 act2",
			wantTitleEN: "Diamond no Ace: Act II",
			wantSeason:  2,
			wantEp:      21,
			wantRes:     "1080p",
			wantSource:  "CR",
		},
		{
			name:        "标点紧贴季度（。Season 2）",
			raw:         "[黒ネズミたち] 侦探已经，死了。Season 2 / Tantei wa Mou, Shindeiru. Season 2 - 08 (ABEMA 1920x1080 AVC AAC MKV)",
			wantGroup:   "黒ネズミたち",
			wantTitle:   "侦探已经，死了。",
			wantTitleEN: "Tantei wa Mou, Shindeiru.",
			wantSeason:  2,
			wantEp:      8,
			wantRes:     "1080p",
			wantSource:  "ABEMA",
		},
		{
			name:        "标点紧贴中文季度（！第二季）",
			raw:         "[黒ネズミたち] 野生的大魔王出现了！第二季 / Yasei no Last Boss ga Arawareta! 2nd Season - 21 (ABEMA 1920x1080 AVC AAC MKV)",
			wantGroup:   "黒ネズミたち",
			wantTitle:   "野生的大魔王出现了！",
			wantTitleEN: "Yasei no Last Boss ga Arawareta!",
			wantSeason:  2,
			wantEp:      21,
			wantRes:     "1080p",
			wantSource:  "ABEMA",
		},
		{
			name:        "集数带括号总集数 [09(57)]",
			raw:         "【豌豆字幕组】[药屋少女的呢喃（药师少女的独语）/ Kusuriya no Hitorigoto S3][09(57)][繁体][1080P][MP4]",
			wantGroup:   "豌豆字幕组",
			wantTitle:   "药屋少女的呢喃（药师少女的独语）",
			wantTitleEN: "Kusuriya no Hitorigoto",
			wantSeason:  3,
			wantEp:      9,
			wantRes:     "1080p",
			wantSub:     "繁",
		},
		{
			name:       "前缀+第X集+副标题+TVRIP+多语MKV",
			raw:        "[银色子弹字幕组][名侦探柯南][数码重映第829集 不可思议的少年][TVRIP][简繁日多语MKV][PGS][1080P]",
			wantGroup:  "银色子弹字幕组",
			wantTitle:  "名侦探柯南",
			wantEp:     829,
			wantRes:    "1080p",
			wantSource: "TVRip",
			wantSub:    "简繁日",
		},
		{
			name:        "跨圆括号标签双语标题 (无修版)",
			raw:         "[LoliHouse] 与暗黑召唤师秘密恋爱中(无修版) / Dark Summoner to Dekiteiru (UNCENSORED) - 09 [WebRip 1080p HEVC-10bit AAC][无字幕]",
			wantGroup:   "LoliHouse",
			wantTitle:   "与暗黑召唤师秘密恋爱中",
			wantTitleEN: "Dark Summoner to Dekiteiru",
			wantEp:      9,
			wantRes:     "1080p",
			wantSource:  "WebRip",
		},
		{
			name:       "8K 4320p 分辨率",
			raw:        "[沸班亚马制作组] 黑色五叶草 第二季 - 09 [BILIBILI WebRip 8K_4320p H265 Veryslow AAC][简繁内封字幕]",
			wantGroup:  "沸班亚马制作组",
			wantTitle:  "黑色五叶草",
			wantSeason: 2,
			wantEp:     9,
			wantRes:    "4320p",
			wantSource: "Bilibili",
			wantSub:    "简繁",
		},
		{
			name:        "剧场版开头 + 无集数",
			raw:         "[LoliHouse] 剧场版 我内心的糟糕念头 / Gekijouban Boku no Kokoro no Yabai Yatsu [WebRip 1080p HEVC-10bit AAC][简繁内封字幕]",
			wantGroup:   "LoliHouse",
			wantTitle:   "剧场版 我内心的糟糕念头",
			wantTitleEN: "Gekijouban Boku no Kokoro no Yabai Yatsu",
			wantEp:      0,
			wantRes:     "1080p",
			wantSource:  "WebRip",
			wantSub:     "简繁",
		},
		{
			name:       "小写副词不误切双语（restart）",
			raw:        "[ANi]  魔法少女育成计划 restart - 09 [1080P][Baha][WEB-DL][AAC AVC][CHT][MP4]",
			wantGroup:  "ANi",
			wantTitle:  "魔法少女育成计划 restart",
			wantEp:     9,
			wantRes:    "1080p",
			wantSource: "Baha",
			wantSub:    "繁",
		},
		{
			name:       "多方括号双语（基础模式取首标题块）",
			raw:        "[GM-Team][国漫][逆天邪神 第2季][Against the Gods Ⅱ][2026][30-35][HEVC][GB][4K]",
			wantGroup:  "GM-Team",
			wantTitle:  "逆天邪神",
			wantSeason: 2,
			wantEp:     0,
			wantRes:    "2160p",
			wantSub:    "简",
		},
	}

	p := mustNew(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := p.Parse(tt.raw)
			if got.Group() != tt.wantGroup {
				t.Errorf("Group = %q, want %q", got.Group(), tt.wantGroup)
			}
			if got.Title != tt.wantTitle {
				t.Errorf("Title = %q, want %q", got.Title, tt.wantTitle)
			}
			if tt.wantTitleJP != "" && got.TitleJP != tt.wantTitleJP {
				t.Errorf("TitleJP = %q, want %q", got.TitleJP, tt.wantTitleJP)
			}
			if tt.wantTitleEN != "" && got.TitleEN != tt.wantTitleEN {
				t.Errorf("TitleEN = %q, want %q", got.TitleEN, tt.wantTitleEN)
			}
			if got.Season != tt.wantSeason {
				t.Errorf("Season = %d, want %d", got.Season, tt.wantSeason)
			}
			if got.Episode != tt.wantEp {
				t.Errorf("Episode = %d, want %d", got.Episode, tt.wantEp)
			}
			if tt.wantRes != "" && got.Resolution != tt.wantRes {
				t.Errorf("Resolution = %q, want %q", got.Resolution, tt.wantRes)
			}
			if tt.wantSource != "" && got.Source != tt.wantSource {
				t.Errorf("Source = %q, want %q", got.Source, tt.wantSource)
			}
			if tt.wantSub != "" && got.Sub() != tt.wantSub {
				t.Errorf("Sub = %q, want %q", got.Sub(), tt.wantSub)
			}
		})
	}
}

func BenchmarkParseMikanRSS(b *testing.B) {
	cases := loadMikanCases(b)
	p := mustNew(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = p.Parse(cases[i%len(cases)].Raw)
	}
}
