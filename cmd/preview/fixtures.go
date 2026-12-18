package main

import (
	_ "embed"
	"fmt"
	"sort"
	"strings"

	"cindle.dev/blog/internal/markdown"
	"cindle.dev/blog/internal/view"
)

// samplePostMD 是預覽用的文章原稿，刻意塞滿真實寫作會出現的元素。
//
//go:embed sample.md
var samplePostMD string

// longPostMD 是一篇很長的文章（十幾個段落、程式碼、表格、清單），
// 用來看目錄會不會一直停在畫面上、固定外框的文章頁捲動起來是否正常。
//
//go:embed long.md
var longPostMD string

// glossaryPostMD 用來看「名詞解釋」：## 名詞解釋 底下是 #### 名詞（不進目錄），正文用 [名詞](#id) 連過去。
//
//go:embed glossary.md
var glossaryPostMD string

// featuresPostMD 用來看新語法（任務清單、摺疊、腳註、定義列表、提示框）在公開站的樣子。
//
//go:embed features.md
var featuresPostMD string

// 這個檔案是假資料。真資料上線後它仍然有價值：
// 改版面時不必連到 Firestore，而且內容刻意塞滿各種邊界情況
// （超長標題、沒有封面、沒有摘要、中英混排、表格、程式碼），
// 專門用來把版面做壞的地方逼出來。

func fixtureSite() view.Site {
	return view.Site{
		Name:     "Cindle",
		Tagline:  "SRE / Backend Engineer — 寫 Go，也寫踩過的坑",
		BaseURL:  baseURL,
		Lang:     "zh-Hant",
		BuildTag: "dev",
		Author: view.Author{
			Name:   "Cindle",
			Bio:    "Backend 與 SRE 工程師，現在開發 AIGC 應用程式，自學 Go 與 Rust。把踩過的坑寫下來，免得再踩一次",
			Avatar: "/static/img/avatar.svg",
			Email:  "hi@example.com",
		},
		Nav: []view.NavItem{
			{Label: "文章", Href: "/posts"},
			{Label: "知識庫", Href: "/notes"},
			{Label: "標籤", Href: "/tags"},
			{Label: "關於", Href: "/about"},
		},
		Social: []view.SocialLink{
			{Label: "GitHub", Href: "https://github.com/", Icon: "github"},
			{Label: "RSS", Href: "/feed.xml", Icon: "rss"},
			{Label: "Email", Href: "mailto:hi@example.com", Icon: "email"},
		},
	}
}

var (
	tagGo    = view.Tag{Slug: "go", Name: "Go", Count: 12}
	tagK8s   = view.Tag{Slug: "kubernetes", Name: "Kubernetes", Count: 8}
	tagGCP   = view.Tag{Slug: "gcp", Name: "GCP", Count: 5}
	tagSRE   = view.Tag{Slug: "sre", Name: "SRE", Count: 7}
	tagPerf  = view.Tag{Slug: "performance", Name: "Performance", Count: 3}
	tagTerra = view.Tag{Slug: "terraform", Name: "Terraform", Count: 4}
)

func fixturePosts() []view.PostSummary {
	return []view.PostSummary{
		{
			Slug:        "cloud-run-cold-start",
			Title:       "把 Cloud Run 冷啟動從 1.8s 壓到 240ms",
			Summary:     "scale-to-zero 很香，但第一個倒楣的使用者要等將近兩秒。這篇記錄我怎麼拆解冷啟動的組成，以及哪些手段真的有效、哪些只是心理作用。",
			Tags:        []view.Tag{tagGCP, tagGo, tagPerf},
			PublishedAt: daysAgo(3),
			ReadingMin:  11,
			Pinned:      true,
			Cover: &view.Image{
				URL: "/static/img/placeholder-1.svg", Alt: "冷啟動時間分解圖", Width: 800, Height: 500,
			},
		},
		{
			Slug:        "building-this-blog",
			Title:       "用 Go、Firestore 與 Cloud Run 架一個零成本的部落格",
			Summary:     "從限制、架構、搜尋、快取到部署，把這個專案的每個決定與踩過的坑一次講完。",
			Tags:        []view.Tag{tagGo, tagGCP},
			PublishedAt: daysAgo(1),
			ReadingMin:  14,
		},
		{
			Slug:        "firestore-cost-trap",
			Title:       "Firestore 免費額度的三個陷阱",
			Summary:     "每天 50,000 次讀取聽起來很多，直到你發現一個沒加索引的查詢可以在三分鐘內把它燒光。",
			Tags:        []view.Tag{tagGCP},
			PublishedAt: daysAgo(12),
			ReadingMin:  7,
		},
		{
			Slug:        "go-http-timeouts",
			Title:       "net/http 的 timeout 到底有幾層，我畫了一張圖",
			Summary:     "ReadTimeout、WriteTimeout、IdleTimeout、ReadHeaderTimeout、還有 context 的 deadline — 這五個東西管的根本不是同一段時間。",
			Tags:        []view.Tag{tagGo, tagSRE},
			PublishedAt: daysAgo(24),
			ReadingMin:  14,
		},
		{
			// 故意的邊界情況：超長標題、沒摘要、沒封面
			Slug:        "k8s-probe-misconfiguration",
			Title:       "一個設錯的 readinessProbe 如何讓整個叢集在星期五下午四點連環重啟（以及我學到的三件事）",
			Tags:        []view.Tag{tagK8s, tagSRE},
			PublishedAt: daysAgo(40),
			ReadingMin:  19,
		},
		{
			Slug:        "terraform-state-recovery",
			Title:       "Terraform state 壞掉之後的自救流程",
			Summary:     "先深呼吸，然後不要跑 terraform apply。",
			Tags:        []view.Tag{tagTerra, tagSRE},
			PublishedAt: daysAgo(58),
			ReadingMin:  9,
		},
	}
}

// fixturePinned 是首頁「置頂」區塊的假資料：兩篇文章加一則筆記，最新在前（後端的順序）。
func fixturePinned() []view.PostSummary {
	posts, notes := fixturePosts(), fixtureNotes()
	pin := func(p view.PostSummary) view.PostSummary { p.Pinned = true; return p }
	return []view.PostSummary{pin(posts[0]), pin(notes[1]), pin(posts[3])}
}

func fixtureNotes() []view.PostSummary {
	return []view.PostSummary{
		{
			Slug: "note-kubectl", Kind: view.KindNote, Title: "kubectl 常用指令速查",
			Summary: "自己會回頭翻的那些。持續補充。",
			Tags:    []view.Tag{tagK8s}, PublishedAt: daysAgo(6), ReadingMin: 4,
		},
		{
			Slug: "note-go-concurrency", Kind: view.KindNote, Title: "Go 並行模式整理",
			Summary: "worker pool、fan-in/fan-out、errgroup、semaphore — 什麼情況該用哪個。",
			Tags:    []view.Tag{tagGo}, PublishedAt: daysAgo(17), ReadingMin: 12,
		},
		{
			Slug: "note-sre-oncall", Kind: view.KindNote, Title: "On-call 值班 checklist",
			Tags: []view.Tag{tagSRE}, PublishedAt: daysAgo(30), ReadingMin: 5,
		},
	}
}

// fixtureTagList 的文章數是從假資料算出來的，這樣 /tags 上寫的數字跟點進去看到的篇數一致。
func fixtureTagList() []view.Tag {
	tags := []view.Tag{tagGo, tagK8s, tagSRE, tagGCP, tagTerra, tagPerf}
	for i := range tags {
		tags[i].Count = len(postsWithTag(tags[i].Slug))
	}
	return tags
}

func fixtureBase(site view.Site, m view.Meta) view.Base {
	if m.Canonical == "" {
		m.Canonical = site.BaseURL + "/"
	}
	return view.Base{Site: site, Meta: m}
}

func fixtureHome(site view.Site) view.HomeVM {
	return view.HomeVM{
		Base: fixtureBase(site, view.Meta{
			Title:       site.Name,
			Description: site.Tagline,
			Canonical:   site.BaseURL + "/",
			OGType:      "website",
		}),
		Intro: `<p>嗨，我是 Cindle。白天做 SRE，維運跑在 GCP 與 Kubernetes 上的服務；晚上寫 Go，把白天踩到的坑補起來。</p>` +
			`<p>這裡放兩種東西：<strong>文章</strong>是有頭有尾、講一個完整問題的長篇；<strong>知識庫</strong>是會被我反覆回頭翻、持續更新的筆記。</p>`,
		RecentPosts: fixturePosts()[:3],
		RecentNotes: fixtureNotes(),
		TopTags:     fixtureTagList(),
		PinnedPosts: fixturePinned(),
	}
}

func fixtureList(site view.Site, heading, desc, path string) view.ListVM {
	posts := fixturePosts()
	switch {
	case strings.HasPrefix(path, "/notes"):
		posts = fixtureNotes()
	case strings.HasPrefix(path, "/tags/"):
		// 標籤頁是唯一會同時出現文章與筆記的列表，拿來測「依種類篩選」；
		// 只留下有這個標籤的，跟真正的 handler 一樣（ListPublished 會帶 tag 去查）
		posts = postsWithTag(strings.TrimPrefix(path, "/tags/"))
	}
	pagination := view.Pagination{Page: 1, TotalPages: 3, NextURL: path + "?page=2"}
	if strings.HasPrefix(path, "/tags/") {
		pagination = view.Pagination{Page: 1, TotalPages: 1} // 假資料很少，標籤頁只有一頁
	}
	return view.ListVM{
		Base: fixtureBase(site, view.Meta{
			Title:       heading,
			Description: desc,
			Canonical:   site.BaseURL + path,
			OGType:      "website",
			Breadcrumb:  []view.Crumb{{Label: heading}},
		}),
		Heading:     heading,
		Description: desc,
		Posts:       posts,
		Pagination:  pagination,
	}
}

// postsWithTag 回傳文章與筆記裡有這個標籤的（新的在前）。
func postsWithTag(slug string) []view.PostSummary {
	var out []view.PostSummary
	for _, p := range append(fixturePosts(), fixtureNotes()...) {
		for _, t := range p.Tags {
			if t.Slug == slug {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// fixtureTagName 由 slug 找顯示名稱（SRE、GCP 這種全大寫的不能用首字大寫湊）；找不到就原樣回傳。
func fixtureTagName(slug string) string {
	for _, t := range []view.Tag{tagGo, tagK8s, tagSRE, tagGCP, tagTerra, tagPerf} {
		if t.Slug == slug {
			return t.Name
		}
	}
	return slug
}

func fixtureTags(site view.Site) view.TagIndexVM {
	return view.TagIndexVM{
		Base: fixtureBase(site, view.Meta{
			Title:       "標籤",
			Description: "依主題瀏覽所有文章與筆記。",
			Canonical:   site.BaseURL + "/tags",
			Breadcrumb:  []view.Crumb{{Label: "標籤"}},
		}),
		Tags: fixtureTagList(),
	}
}

func fixtureAbout(site view.Site) view.AboutVM {
	return view.AboutVM{
		Base: fixtureBase(site, view.Meta{
			Title:       "關於",
			Description: site.Author.Bio,
			Canonical:   site.BaseURL + "/about",
			Breadcrumb:  []view.Crumb{{Label: "關於"}},
		}),
	}
}

func fixtureSearch(site view.Site) view.SearchVM {
	return view.SearchVM{
		Base: fixtureBase(site, view.Meta{
			Title:       "搜尋",
			Description: "搜尋站內所有文章與筆記。",
			Canonical:   site.BaseURL + "/search",
			NoIndex:     true, // 搜尋頁沒有索引價值
			Breadcrumb:  []view.Crumb{{Label: "搜尋"}},
		}),
	}
}

func fixtureError(site view.Site) view.ErrorVM {
	return view.ErrorVM{
		Base: fixtureBase(site, view.Meta{
			Title:     "找不到頁面",
			Canonical: site.BaseURL + "/404",
			NoIndex:   true,
		}),
		Code:    404,
		Message: "這個頁面不存在，或是已經被我搬走了。",
	}
}

func fixturePost(site view.Site, slug string) view.PostVM {
	all := fixturePosts()
	summary := all[0]
	for _, p := range all {
		if p.Slug == slug {
			summary = p
			break
		}
	}

	published := summary.PublishedAt
	updated := daysAgo(1)

	// 內文用真的 markdown.Render 轉出來，預覽看到的就是後台存檔後的真實輸出
	md := samplePostMD
	switch slug {
	case "building-this-blog":
		md = longPostMD
	case "go-http-timeouts":
		md = glossaryPostMD
	case "k8s-probe-misconfiguration":
		md = featuresPostMD
	}
	rendered, err := markdown.Render(md)
	if err != nil {
		panic(err) // 預覽伺服器的假資料壞了就直接炸，比顯示空白頁好找
	}
	toc := make([]view.TOCItem, len(rendered.TOC))
	for i, t := range rendered.TOC {
		toc[i] = view.TOCItem{Level: t.Level, Text: t.Text, Anchor: t.Anchor}
	}
	summary.ReadingMin = rendered.ReadingMin

	return view.PostVM{
		Base: fixtureBase(site, view.Meta{
			Title:       summary.Title,
			Description: summary.Summary,
			Canonical:   fmt.Sprintf("%s/posts/%s", site.BaseURL, summary.Slug),
			OGType:      "article",
			PublishedAt: &published,
			UpdatedAt:   &updated,
			Keywords:    []string{"Cloud Run", "Go", "冷啟動", "GCP"},
			Breadcrumb: []view.Crumb{
				{Label: "文章", Href: "/posts"},
				{Label: summary.Title},
			},
		}),
		Post: view.PostDetail{
			PostSummary: summary,
			UpdatedAt:   &updated,
			HasCode:     rendered.HasCode,
			HTML:        rendered.HTML,
			TOC:         toc,
			Related:     all[1:4],
			Prev:        &all[1],
			Next:        &all[2],
		},
	}
}

// fixtureSearchIndex 是預覽用的 /search-index.json：用上面的文章與筆記組出來，
// 同時當作 view.SearchIndexItem 的範例資料。內文刻意放一些只出現在內文的關鍵字，
// 用來試「摘要沒命中時，從內文截一段」的行為。
func fixtureSearchIndex() []view.SearchIndexItem {
	bodies := map[string]string{
		"cloud-run-cold-start":       "冷啟動的時間大致可以拆成三段：拉映像、啟動容器、執行 main。我把映像換成 distroless 之後，第一段從 600ms 降到 90ms；min-instances 設為 1 可以完全避開，但每個月多一筆固定費用。",
		"firestore-cost-trap":        "第一個陷阱是沒有索引的複合查詢；第二個是 listener 在背景分頁一直重連；第三個是 offset 分頁，跳過的文件一樣算讀取。",
		"go-http-timeouts":           "ReadHeaderTimeout 管讀完 request header 的時間，ReadTimeout 管整個 request，WriteTimeout 從 header 讀完開始算。context 的 deadline 是 handler 內部的事，跟連線層的 timeout 互不相干。",
		"k8s-probe-misconfiguration": "readinessProbe 的 initialDelaySeconds 設成 0，應用程式還沒暖機就被判定為 not ready，流量全部打到剩下的 pod，連鎖重啟。",
		"terraform-state-recovery":   "先備份 state，再用 terraform state list 看資源還在不在；用 import 把孤兒資源接回來，不要手動編輯 state 檔。",
		"note-kubectl":               "kubectl get pods -o wide、kubectl logs -f --tail=100、kubectl rollout restart deployment/<name>。",
		"note-go-concurrency":        "errgroup 適合一組任務任一失敗就全部取消；semaphore 限制同時執行的數量；worker pool 則是固定數量的 goroutine 從 channel 取工作。",
		"note-sre-oncall":            "值班前確認通知管道、runbook 連結、最近一次部署的 rollback 指令。",
	}
	var out []view.SearchIndexItem
	for _, group := range [][]view.PostSummary{fixturePosts(), fixtureNotes()} {
		for _, p := range group {
			kind := p.Kind
			if kind == "" {
				kind = view.KindPost
			}
			tags := make([]view.SearchIndexTag, 0, len(p.Tags))
			for _, t := range p.Tags {
				tags = append(tags, view.SearchIndexTag{Slug: t.Slug, Name: t.Name})
			}
			out = append(out, view.SearchIndexItem{
				Slug: p.Slug, Kind: kind, Title: p.Title, Summary: p.Summary,
				Tags: tags, Date: p.PublishedAt.UTC().Format("2006-01-02"),
				ReadingMin: p.ReadingMin, Text: bodies[p.Slug],
			})
		}
	}
	// 跟真的索引一樣：新到舊
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date > out[j].Date })
	return out
}
