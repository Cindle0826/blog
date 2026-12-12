package view

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// TimelineEntry 是時間線上的一列：一則文章或筆記，加上畫面需要的相對資訊。
//
// 整站的版面都是一條豎線，日期寫在線外，兩則之間的距離就是它們相隔的天數。
// 這些「天數、相對時間、月份分隔」都是畫面邏輯，所以放在 view 層算好，
// 模板只負責排版，handler 也不必知道。
type TimelineEntry struct {
	PostSummary

	Ago      string // "今天" / "3 天前" / "2 週前" / "4 個月前"
	Newest   bool   // 整串裡最新的一則（列表第二頁以後由模板自己判斷要不要標）
	NewMonth bool   // 跟前一則（較新）不同年月：列表頁會在它前面插一個月份標題
	Year     int
	Month    string // "12 月"
	GapPx    int    // 與前一則（較新）的間距，由相隔天數換算；第一則為 0
}

// 間距：每相隔一天 6px，夾在 [gapMin, gapMax] 之間——
// 同一天的兩則也不能貼在一起，隔了一年也不能把版面撐破。
const (
	gapPerDay = 6
	gapMin    = 22
	gapMax    = 150
)

// BuildTimeline 把幾串文章（通常是文章與筆記）依發布日期由新到舊合併成一條時間線。
// now 由呼叫端傳入，測試才不必依賴現在時間。
func BuildTimeline(now time.Time, lang string, lists ...[]PostSummary) []TimelineEntry {
	var all []PostSummary
	for _, l := range lists {
		all = append(all, l...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].PublishedAt.After(all[j].PublishedAt) })

	out := make([]TimelineEntry, len(all))
	today := dayNumber(now)
	for i, p := range all {
		t := p.PublishedAt.In(SiteZone)
		e := TimelineEntry{
			PostSummary: p,
			Ago:         agoText(lang, today-dayNumber(p.PublishedAt)),
			Newest:      i == 0,
			Year:        t.Year(),
			Month:       monthLabel(lang, t.Month()),
		}
		if i == 0 {
			e.NewMonth = true
		} else {
			prev := all[i-1].PublishedAt.In(SiteZone)
			e.NewMonth = prev.Year() != t.Year() || prev.Month() != t.Month()
			gap := dayNumber(all[i-1].PublishedAt) - dayNumber(p.PublishedAt)
			e.GapPx = min(max(gap*gapPerDay, gapMin), gapMax)
		}
		out[i] = e
	}
	return out
}

// dayNumber 回傳站台時區（SiteZone）的日期是 epoch 起算的第幾天。
// 用「日曆日」而不是「經過的小時數」相減，跨日光節約時間也不會差一天。
func dayNumber(t time.Time) int {
	y, m, d := t.In(SiteZone).Date()
	return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

func agoText(lang string, days int) string {
	zh := strings.HasPrefix(lang, "zh")
	switch {
	case days <= 0:
		if zh {
			return "今天"
		}
		return "today"
	case days < 14:
		if zh {
			return fmt.Sprintf("%d 天前", days)
		}
		return fmt.Sprintf("%d days ago", days)
	case days < 60:
		if zh {
			return fmt.Sprintf("%d 週前", days/7)
		}
		return fmt.Sprintf("%d weeks ago", days/7)
	default:
		if zh {
			return fmt.Sprintf("%d 個月前", days/30)
		}
		return fmt.Sprintf("%d months ago", days/30)
	}
}

func monthLabel(lang string, m time.Month) string {
	if strings.HasPrefix(lang, "zh") {
		return fmt.Sprintf("%d 月", int(m))
	}
	return m.String()
}
