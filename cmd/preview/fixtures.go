package main

import (
	_ "embed"
	"fmt"
	"strings"

	"cindle.dev/blog/internal/markdown"
	"cindle.dev/blog/internal/view"
)

// samplePostMD 是預覽用的文章原稿，刻意塞滿真實寫作會出現的元素。
//
//go:embed sample.md
var samplePostMD string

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
			Bio:    "後端與 SRE 工程師，主要寫 Go 與 Kubernetes。把踩過的坑寫下來，免得再踩一次。",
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

func fixtureTagList() []view.Tag {
	return []view.Tag{tagGo, tagK8s, tagSRE, tagGCP, tagTerra, tagPerf}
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
	}
}

func fixtureList(site view.Site, heading, desc, path string) view.ListVM {
	posts := fixturePosts()
	switch {
	case strings.HasPrefix(path, "/notes"):
		posts = fixtureNotes()
	case strings.HasPrefix(path, "/tags/"):
		// 標籤頁是唯一會同時出現文章與筆記的列表，拿來測「依種類篩選」
		posts = append(posts, fixtureNotes()...)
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
		Pagination: view.Pagination{
			Page: 1, TotalPages: 3, NextURL: path + "?page=2",
		},
	}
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
		HTML: `<p>後端與 SRE 工程師，人在台灣。</p>` +
			`<p>平常的工作大概是：讓服務不要掛、掛了要知道、知道了要修得快。工具箱裡主要是 <code>Go</code>、<code>Kubernetes</code>、<code>Terraform</code>，再加上一堆用完即丟的 shell script。</p>` +
			`<h2 id="why">為什麼寫這個 blog</h2>` +
			`<p>因為同一個坑我踩過兩次。</p>`,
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
	rendered, err := markdown.Render(samplePostMD)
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
