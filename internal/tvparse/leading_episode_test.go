package tvparse

import "testing"

// 网络压制剧集常见命名：01.1080p.HD国语中字无水印[xxx].mkv（数字开头 + 分隔符，
// 文件名以 ] 结尾，旧规则无法解析 → 扫描后无法关联剧集）。
func TestParseVideoPathLeadingNumberInShowFolder(t *testing.T) {
	cases := []struct {
		path       string
		wantEP     int
		wantSeries string
	}{
		{`K:\movies\电视剧\大明王朝1566\大明王朝1566\01.1080p.HD国语中字无水印[最新电影www.5266ys.com].mkv`, 1, "大明王朝1566"},
		{`K:\movies\电视剧\大明王朝1566\大明王朝1566\46.1080p.HD国语中字无水印[最新电影www.5266ys.com].mkv`, 46, "大明王朝1566"},
		{`K:\tv\Show.Name\01 - Pilot.mkv`, 1, "Show.Name"},
		{`K:\tv\Show.Name\002.Title.720p.mkv`, 2, "Show.Name"},
	}
	for _, c := range cases {
		info, ok := ParseVideoPath(c.path)
		if !ok {
			t.Fatalf("ParseVideoPath(%q) not ok", c.path)
		}
		if info.EpisodeNum != c.wantEP {
			t.Errorf("ParseVideoPath(%q) episode=%d want %d", c.path, info.EpisodeNum, c.wantEP)
		}
		if info.SeriesTitle != c.wantSeries {
			t.Errorf("ParseVideoPath(%q) series=%q want %q", c.path, info.SeriesTitle, c.wantSeries)
		}
		if info.SeasonNum != 1 {
			t.Errorf("ParseVideoPath(%q) season=%d want 1", c.path, info.SeasonNum)
		}
	}
}

func TestParseLooseEpisodeNumberLeadingNumber(t *testing.T) {
	ep, ok := ParseLooseEpisodeNumber(`01.1080p.HD国语中字无水印[最新电影www.5266ys.com]`, "大明王朝1566")
	if !ok || ep != 1 {
		t.Fatalf("ParseLooseEpisodeNumber leading = (%d,%v) want (1,true)", ep, ok)
	}
}

// 年份/分辨率开头的 4 位数字不能被当成集数。
func TestParseVideoPathDoesNotMisprefixedNumber(t *testing.T) {
	for _, p := range []string{
		`E:\tv\Show\1917.2019.1080p.BluRay.mkv`,
		`E:\tv\Show\1080p.HD国语中字.mkv`,
	} {
		if info, ok := ParseVideoPath(p); ok {
			t.Errorf("ParseVideoPath(%q) should not parse, got ep=%d series=%q", p, info.EpisodeNum, info.SeriesTitle)
		}
	}
}
