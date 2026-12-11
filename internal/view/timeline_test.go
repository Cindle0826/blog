package view

import (
	"testing"
	"time"
)

func at(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 12, 0, 0, 0, time.Local)
}

func TestBuildTimelineMergesAndSorts(t *testing.T) {
	now := at(2026, 12, 10)
	posts := []PostSummary{
		{Slug: "p-old", Kind: KindPost, PublishedAt: at(2026, 9, 1)},
		{Slug: "p-new", Kind: KindPost, PublishedAt: at(2026, 12, 8)},
	}
	notes := []PostSummary{
		{Slug: "n-mid", Kind: KindNote, PublishedAt: at(2026, 11, 20)},
	}

	got := BuildTimeline(now, "zh-Hant", posts, notes)
	want := []string{"p-new", "n-mid", "p-old"}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i, s := range want {
		if got[i].Slug != s {
			t.Errorf("got[%d] = %s, want %s", i, got[i].Slug, s)
		}
	}
	if !got[0].Newest || got[1].Newest || got[2].Newest {
		t.Errorf("只有第一則該是 Newest: %v %v %v", got[0].Newest, got[1].Newest, got[2].Newest)
	}
	if !got[1].IsNote() || got[0].IsNote() {
		t.Error("IsNote 應該跟著 Kind")
	}
}

func TestBuildTimelineDoesNotMutateInput(t *testing.T) {
	posts := []PostSummary{
		{Slug: "a", PublishedAt: at(2026, 1, 1)},
		{Slug: "b", PublishedAt: at(2026, 2, 1)},
	}
	BuildTimeline(at(2026, 3, 1), "zh-Hant", posts)
	if posts[0].Slug != "a" || posts[1].Slug != "b" {
		t.Error("BuildTimeline 不應該改動傳進來的切片順序")
	}
}

func TestBuildTimelineGap(t *testing.T) {
	now := at(2026, 12, 10)
	entries := []PostSummary{
		{Slug: "e0", PublishedAt: at(2026, 12, 10)},
		{Slug: "e1", PublishedAt: at(2026, 12, 10)}, // 同一天：夾到下限
		{Slug: "e2", PublishedAt: at(2026, 12, 5)},  // 5 天：30px
		{Slug: "e3", PublishedAt: at(2026, 6, 1)},   // 半年：夾到上限
	}
	got := BuildTimeline(now, "zh-Hant", entries)

	cases := []struct {
		i    int
		want int
	}{{0, 0}, {1, gapMin}, {2, 5 * gapPerDay}, {3, gapMax}}
	for _, c := range cases {
		if got[c.i].GapPx != c.want {
			t.Errorf("entries[%d].GapPx = %d, want %d", c.i, got[c.i].GapPx, c.want)
		}
	}
}

func TestBuildTimelineNewMonth(t *testing.T) {
	got := BuildTimeline(at(2026, 12, 10), "zh-Hant", []PostSummary{
		{Slug: "a", PublishedAt: at(2026, 12, 9)},
		{Slug: "b", PublishedAt: at(2026, 12, 1)},  // 同月
		{Slug: "c", PublishedAt: at(2026, 11, 30)}, // 換月
		{Slug: "d", PublishedAt: at(2025, 11, 30)}, // 同月份但不同年
	})
	want := []bool{true, false, true, true}
	for i, w := range want {
		if got[i].NewMonth != w {
			t.Errorf("got[%d].NewMonth = %v, want %v", i, got[i].NewMonth, w)
		}
	}
	if got[0].Month != "12 月" || got[0].Year != 2026 {
		t.Errorf("got[0] = %q %d", got[0].Month, got[0].Year)
	}
}

func TestAgoText(t *testing.T) {
	cases := []struct {
		days int
		want string
	}{
		{-1, "今天"}, {0, "今天"}, {1, "1 天前"}, {13, "13 天前"},
		{14, "2 週前"}, {59, "8 週前"}, {60, "2 個月前"}, {400, "13 個月前"},
	}
	for _, c := range cases {
		if got := agoText("zh-Hant", c.days); got != c.want {
			t.Errorf("agoText(%d) = %q, want %q", c.days, got, c.want)
		}
	}
	if got := agoText("en", 3); got != "3 days ago" {
		t.Errorf("en: %q", got)
	}
}

func TestListVMMixed(t *testing.T) {
	post := PostSummary{Kind: KindPost}
	note := PostSummary{Kind: KindNote}
	cases := []struct {
		name  string
		posts []PostSummary
		want  bool
	}{
		{"空", nil, false},
		{"全是文章", []PostSummary{post, {}}, false}, // 空 Kind 視為文章
		{"全是筆記", []PostSummary{note, note}, false},
		{"混合", []PostSummary{post, note}, true},
	}
	for _, c := range cases {
		if got := (ListVM{Posts: c.posts}).Mixed(); got != c.want {
			t.Errorf("%s: Mixed() = %v, want %v", c.name, got, c.want)
		}
	}
}
