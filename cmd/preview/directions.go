package main

import (
	"fmt"
	htmltmpl "html/template"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"cindle.dev/blog/internal/view"
)

// /directions 是時間線主題的原型，只存在於預覽伺服器。
//
// 每個方向都是一份完整的首頁 + 文章頁，吃同一份假資料，所以差別只在設計本身。
// 模板與 CSS 放在 cmd/preview/directions/，每次請求都重新讀取，改完重新整理就看得到。
//
// 這些是原型：選定方向之後，才把它搬進 web/templates 與 web/static/css。

const directionsDir = "cmd/preview/directions"

type direction struct {
	Key     string
	Name    string
	Concept string
	Fonts   string // Google Fonts 的 CSS URL，只有原型階段才這樣載
	Type    string // 字體組合的說明
	Palette []string
}

var directions = []direction{
	{
		Key:     "t",
		Name:    "時間線主題",
		Concept: "整個網站就是一條時間軸：左邊永遠有一條線，日期寫在線外，實心點是文章、空心點是筆記，間距代表相隔的天數，黃色螢光筆只畫「現在」。首頁、列表、文章、標籤都長在同一條軸上。",
		Fonts:   "https://fonts.googleapis.com/css2?family=Newsreader:opsz,wght@6..72,400..700&family=Hanken+Grotesk:wght@400..600&family=LXGW+WenKai+TC:wght@400;700&family=Noto+Sans+TC:wght@400;500;700&family=IBM+Plex+Mono:wght@400&display=swap",
		Type:    "標題 Newsreader＋霞鶩文楷／內文 Hanken Grotesk＋思源黑體／程式碼 IBM Plex Mono（taste-skill 發牌：newsreader）",
		Palette: []string{"#f6f0eb", "#2c2325", "#9a3c4c"},
	},
}

type directionPage struct {
	Lanes   []tagLane
	Ticks   []laneTick
	Entries []tlEntry
	Dir     direction
	Page    string // "home" | "posts" | "post" | "tags"
	Site    view.Site
	Tags    []view.Tag
	Post    view.PostDetail
	Body    htmltmpl.HTML
}

func registerDirections(mux *http.ServeMux, site view.Site) {
	mux.Handle("GET /directions-assets/", http.StripPrefix("/directions-assets/",
		http.FileServer(http.Dir(directionsDir))))

	// 只剩方向 T（時間線主題）。其他方向在 2026-12-10 定案後都拿掉了，
	// 留著 T 是因為標籤頁的橫線版（buildLanes）還沒搬進正式模板。
	mux.HandleFunc("GET /directions", func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, "/directions/t", http.StatusFound)
	})
	for page, path := range map[string]string{
		"home": "/directions/t", "posts": "/directions/t/posts",
		"post": "/directions/t/post", "tags": "/directions/t/tags",
	} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
			serveDirectionT(w, site, page)
		})
	}
}

func serveDirectionT(w http.ResponseWriter, site view.Site, page string) {
	home := fixtureHome(site)
	post := fixturePost(site, "cloud-run-cold-start").Post

	entries := buildTimeline()
	lanes, ticks := buildLanes(entries)

	renderDirection(w, "t-"+page, directionPage{
		Entries: entries,
		Lanes:   lanes,
		Ticks:   ticks,
		Dir:     directions[0],
		Page:    page,
		Site:    site,
		Tags:    home.TopTags,
		Post:    post,
		Body:    htmltmpl.HTML(post.HTML),
	})
}

func renderDirection(w http.ResponseWriter, name string, data directionPage) {
	t, err := htmltmpl.New("").Funcs(directionFuncs).ParseGlob(filepath.Join(directionsDir, "*.gohtml"))
	if err != nil {
		log.Printf("directions 模板載入失敗: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := t.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("directions 渲染 %s 失敗: %v", name, err)
	}
}

var directionFuncs = htmltmpl.FuncMap{
	"ymd":   func(t time.Time) string { return t.Format("2006.01.02") },
	"md":    func(t time.Time) string { return t.Format("01.02") },
	"iso":   func(t time.Time) string { return t.Format("2006-01-02") },
	"upper": strings.ToUpper,
	"now":   time.Now,
}

// tlEntry 是時間線的一筆：文章與知識庫筆記混在一起，依日期由新到舊。
// 欄位是畫面要用的衍生資料，全部在這裡算好，模板只負責擺。
// （正式站的對應實作是 internal/view 的 BuildTimeline。）
type tlEntry struct {
	Kind     string // 文章 | 筆記
	Title    string
	Summary  string
	Tags     []view.Tag
	Date     time.Time
	Reading  int
	Newest   bool   // 最新的一則
	Ago      string // 「3 天前」
	GapPx    int    // 與上一則（較新的）相隔天數換成的間距
	Month    string // 「12 月」
	Year     int
	NewMonth bool    // 這個月份的第一則
	Left     float64 // 橫向年表上的位置，0–100，越新越靠右（標籤頁用）
}

func buildTimeline() []tlEntry {
	var out []tlEntry
	add := func(kind string, ps []view.PostSummary) {
		for _, p := range ps {
			out = append(out, tlEntry{
				Kind: kind, Title: p.Title, Summary: p.Summary,
				Tags: p.Tags, Date: p.PublishedAt, Reading: p.ReadingMin,
			})
		}
	}
	add("文章", fixturePosts())
	add("筆記", fixtureNotes())
	sort.Slice(out, func(i, j int) bool { return out[i].Date.After(out[j].Date) })

	today := time.Now().Truncate(24 * time.Hour)
	oldest := out[len(out)-1].Date
	span := today.Sub(oldest).Hours() / 24
	for i := range out {
		e := &out[i]
		days := int(today.Sub(e.Date.Truncate(24*time.Hour)).Hours() / 24)
		switch {
		case days <= 0:
			e.Ago = "今天"
		case days < 14:
			e.Ago = fmt.Sprintf("%d 天前", days)
		case days < 60:
			e.Ago = fmt.Sprintf("%d 週前", days/7)
		default:
			e.Ago = fmt.Sprintf("%d 個月前", days/30)
		}
		e.Newest = i == 0
		e.Month = fmt.Sprintf("%d 月", int(e.Date.Month()))
		e.Year = e.Date.Year()
		e.NewMonth = i == 0 || out[i-1].Date.Month() != e.Date.Month()
		if i > 0 {
			gap := int(out[i-1].Date.Sub(e.Date).Hours() / 24)
			e.GapPx = min(max(gap*6, 22), 150)
		}
		e.Left = 100 - float64(days)/span*100
	}
	return out
}

// 標籤頁：每個標籤一條橫線，每一則文章／筆記是線上的一個點，橫軸是時間。
type laneDot struct {
	Left        float64
	Title, Kind string
	Date        string
	Newest      bool
}

type tagLane struct {
	Tag  view.Tag
	Dots []laneDot
}

type laneTick struct {
	Left  float64
	Label string
}

func buildLanes(entries []tlEntry) ([]tagLane, []laneTick) {
	if len(entries) == 0 {
		return nil, nil
	}
	index := map[string]*tagLane{}
	var order []string
	for _, e := range entries {
		for _, t := range e.Tags {
			l, ok := index[t.Slug]
			if !ok {
				l = &tagLane{Tag: t}
				index[t.Slug] = l
				order = append(order, t.Slug)
			}
			l.Dots = append(l.Dots, laneDot{Left: e.Left, Title: e.Title, Kind: e.Kind, Date: e.Date.Format("2006.01.02"), Newest: e.Newest})
		}
	}
	lanes := make([]tagLane, 0, len(order))
	for _, k := range order {
		lanes = append(lanes, *index[k])
	}
	sort.SliceStable(lanes, func(i, j int) bool { return len(lanes[i].Dots) > len(lanes[j].Dots) })

	today := time.Now().Truncate(24 * time.Hour)
	oldest := entries[len(entries)-1].Date.Truncate(24 * time.Hour)
	span := today.Sub(oldest).Hours() / 24
	var ticks []laneTick
	for m := time.Date(oldest.Year(), oldest.Month()+1, 1, 0, 0, 0, 0, oldest.Location()); !m.After(today); m = m.AddDate(0, 1, 0) {
		days := today.Sub(m).Hours() / 24
		ticks = append(ticks, laneTick{Left: 100 - days/span*100, Label: fmt.Sprintf("%d 月", int(m.Month()))})
	}
	return lanes, ticks
}
