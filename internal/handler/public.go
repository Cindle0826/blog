package handler

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"cindle.dev/blog/internal/httpx"
	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
)

const (
	NotFoundMsg    = "這個頁面不存在，或是已經被我搬走了。"
	ServerErrorMsg = "伺服器出了點問題，請稍後再試。"
	PerPage        = 10
	HomeRecent     = 5
	HomeTopTags    = 8
	KindPost       = "post"
	KindNote       = "note"
	OGTypeWebsite  = "website"
	OGTypeArticle  = "article"
	HomePinned     = 3
	PostRelated    = 3
)

type publicPosts interface {
	GetPublishedBySlug(ctx context.Context, slug string) (*store.Post, error)
	ListPublished(ctx context.Context, kind, tag string, page, perPage int) ([]store.Post, error)
	CountPublished(ctx context.Context, kind, tag string) (int, error)
	ListAllPublished(ctx context.Context) ([]store.Post, error)
	ListPinned(ctx context.Context, limit int) ([]store.Post, error)
	Neighbors(ctx context.Context, publishedAt time.Time) (prev, next *store.Post, err error)
	ListRelated(ctx context.Context, tagSlugs []string, excludeID string, limit int) ([]store.Post, error)
}

type publicTags interface {
	List(ctx context.Context) ([]store.Tag, error)
}

type pageRenderer interface {
	Render(w http.ResponseWriter, status int, page string, data any) error
}

type listConfig struct {
	Kind    string
	Tag     string
	Path    string
	Heading string
	Desc    string
	Crumbs  []view.Crumb
	Active  *view.Tag
}

// http.ResponseWriter 這裡不是組合，而是直接嵌入，就是免去複寫需要實現的方法
type cacheWriter struct {
	http.ResponseWriter
	value string
}

type NoDirFS struct {
	fs fs.FS
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	Lastmod string `xml:"lastmod,omitempty"` // 空字串就整個欄位不輸出
}

type sitemapSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"` // attr：寫成屬性，不是子元素
	URLs    []sitemapURL `xml:"url"`
}

type PublicHandler struct {
	posts publicPosts
	tags  publicTags
	r     pageRenderer
	site  view.Site
}

func NewPublicHandler(posts publicPosts, tags publicTags, r pageRenderer, site view.Site) *PublicHandler {
	return &PublicHandler{
		posts: posts,
		tags:  tags,
		r:     r,
		site:  site,
	}
}

func (h *PublicHandler) Post(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !store.ValidSlug(slug) {
		h.renderError(w, http.StatusNotFound, NotFoundMsg)
		return
	}

	post, err := h.posts.GetPublishedBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.renderError(w, http.StatusNotFound, NotFoundMsg)
			return
		}
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Post", "[public_handler] errMsg", err)
		return
	}

	allTags, err := h.tags.List(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Post", "[public_handler] errMsg", err)
		return
	}

	tags := tagViews(post.TagSlugs, allTags)

	detail, err := createDetail(post, tags)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Post", "[public_handler] errMsg", err)
		return
	}

	prev, next, err := h.posts.Neighbors(r.Context(), *post.PublishedAt)
	if err != nil {
		httpx.WriteErrLog("伺服器回應失敗", "Post", "[public_handler] errMsg", err)
	}

	related, err := h.posts.ListRelated(r.Context(), post.TagSlugs, post.ID, PostRelated)
	if err != nil {
		httpx.WriteErrLog("伺服器回應失敗", "Post", "[public_handler] errMsg", err)
	}

	if prev != nil {
		if s := createSummary([]store.Post{*prev}, allTags); len(s) > 0 {
			detail.Prev = &s[0]
		}
	}

	if next != nil {
		if n := createSummary([]store.Post{*next}, allTags); len(n) > 0 {
			detail.Next = &n[0]
		}
	}
	relatedSummaries := createSummary(related, allTags)

	detail.Related = relatedSummaries

	meta := h.createMeta(detail, slug)

	vm := view.PostVM{
		Site: h.site,
		Meta: meta,
		Post: detail,
	}

	err = h.r.Render(w, http.StatusOK, "post", vm)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Post", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) renderError(w http.ResponseWriter, status int, msg string) {
	var title string

	switch status {
	case 404:
		title = "找不到頁面"
	case 500:
		title = "伺服器發生錯誤"
	default:
		title = "發生其他錯誤"
	}

	vm := view.ErrorVM{
		Code:    status,
		Message: msg,
		Site:    h.site,
		Meta: view.Meta{
			Title:     title,
			Canonical: h.site.BaseURL + "/404",
			NoIndex:   true,
		},
	}

	err := h.r.Render(w, status, "error", vm)
	if err != nil {
		http.Error(w, "伺服器發生錯誤", http.StatusInternalServerError)
		httpx.WriteErrLog("伺服器回應失敗", "renderError", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) createMeta(detail view.PostDetail, slug string) view.Meta {
	label, href := "文章", "/posts"
	if detail.Kind == view.KindNote {
		label, href = "知識庫", "/notes"
	}

	var tags []string
	for _, tag := range detail.Tags {
		tags = append(tags, tag.Name)
	}

	meta := view.Meta{
		Title:       detail.Title,
		Description: detail.Summary,
		Canonical:   h.site.BaseURL + "/posts/" + slug,
		OGType:      OGTypeArticle,
		Keywords:    tags,
		Breadcrumb: []view.Crumb{
			{
				Label: label,
				Href:  href,
			},
			{
				Label: detail.Title,
			},
		},
		PublishedAt: &detail.PublishedAt,
		UpdatedAt:   detail.UpdatedAt,
	}

	if detail.Cover != nil {
		meta.OGImage = h.site.BaseURL + detail.Cover.URL
	}

	return meta
}

func (h *PublicHandler) NotFound(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	// 判斷結尾是不是 /
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		// 去除 /
		p = strings.TrimRight(p, "/")

		// 防止駭客仿冒路由 //evil.com/ 與判斷 \evil.com/
		if strings.HasPrefix(p, "//") || strings.Contains(p, "\\") {
			w.Header().Set("Cache-Control", "no-store")
			h.renderError(w, http.StatusNotFound, NotFoundMsg)
			return
		}

		if r.URL.RawQuery != "" {
			p += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, p, http.StatusMovedPermanently)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	h.renderError(w, http.StatusNotFound, NotFoundMsg)
}

func (h *PublicHandler) Posts(w http.ResponseWriter, r *http.Request) {
	tags, err := h.tags.List(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	cfg := listConfig{
		Kind:    KindPost,
		Path:    "/posts",
		Heading: "所有文章",
		Desc:    "技術筆記、踩坑紀錄，還有一些雜念。",
		Crumbs: []view.Crumb{
			{
				Label: "所有文章",
			},
		},
	}

	h.listPage(w, r, cfg, tags)
}

func (h *PublicHandler) Notes(w http.ResponseWriter, r *http.Request) {
	tags, err := h.tags.List(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	cfg := listConfig{
		Kind:    KindNote,
		Path:    "/notes",
		Heading: "知識庫",
		Desc:    "整理過、會持續更新的長青內容。",
		Crumbs: []view.Crumb{
			{
				Label: "知識庫",
			},
		},
	}

	h.listPage(w, r, cfg, tags)
}

func (h *PublicHandler) listPage(w http.ResponseWriter, r *http.Request, cfg listConfig, tags []store.Tag) {
	b := r.URL.Query().Has("page")
	p := r.URL.Query().Get("page")

	// 沒帶 page 預設為 /posts or /notes 就是第一頁
	page := 1
	if b {
		if len(p) == 0 {
			h.renderError(w, http.StatusNotFound, NotFoundMsg)
			return
		}

		var err error
		page, err = strconv.Atoi(p)
		if err != nil || page < 1 {
			h.renderError(w, http.StatusNotFound, NotFoundMsg)
			return
		}
	}

	total, err := h.posts.CountPublished(r.Context(), cfg.Kind, cfg.Tag)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	// 特別 case 如果是總數，且是標籤頁的話，如果返回 0 比代表沒有發佈過回傳 0
	if total == 0 && cfg.Active != nil {
		h.renderError(w, http.StatusNotFound, NotFoundMsg)
		return
	}

	// 反之如果有找回文章的話，就要在當前的標籤上添加文章數目
	if cfg.Active != nil {
		cfg.Active.Count = total
	}

	totalPage := max((total+PerPage-1)/PerPage, 1)

	if page > totalPage {
		h.renderError(w, http.StatusNotFound, NotFoundMsg)
		return
	}

	posts, err := h.posts.ListPublished(r.Context(), cfg.Kind, cfg.Tag, page, PerPage)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	var viewSummaries = createSummary(posts, tags)

	pagination := view.Pagination{
		Page:       page,
		TotalPages: totalPage,
	}

	prevUrl, nextUrl := "", ""

	if page < totalPage {
		nextUrl = pageURL(cfg.Path, page+1)
	}
	pagination.NextURL = nextUrl

	if page > 1 {
		prevUrl = pageURL(cfg.Path, page-1)
	}
	pagination.PrevURL = prevUrl

	meta := view.Meta{
		Title:       cfg.Heading,
		Description: cfg.Desc,
		Canonical:   h.site.BaseURL + pageURL(cfg.Path, page),
		OGType:      OGTypeWebsite,
		Breadcrumb:  cfg.Crumbs,
	}

	vm := view.ListVM{
		Site:        h.site,
		Meta:        meta,
		Heading:     cfg.Heading,
		Description: cfg.Desc,
		Posts:       viewSummaries,
		Pagination:  pagination,
		ActiveTag:   cfg.Active,
	}

	err = h.r.Render(w, http.StatusOK, "list", vm)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listpage", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) Home(w http.ResponseWriter, r *http.Request) {

	tags, err := h.tags.List(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Home", "[public_handler] errMsg", err)
		return
	}

	ranked, err := h.rankedTags(r.Context(), tags)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Home", "[public_handler] errMsg", err)
		return
	}

	topTags := ranked
	if len(ranked) > HomeTopTags {
		topTags = ranked[:HomeTopTags]
	}

	posts, err := h.posts.ListPublished(r.Context(), "post", "", 1, HomeRecent)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Home", "[public_handler] errMsg", err)
		return
	}

	notes, err := h.posts.ListPublished(r.Context(), "note", "", 1, HomeRecent)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Home", "[public_handler] errMsg", err)
		return
	}

	pinned, err := h.posts.ListPinned(r.Context(), HomePinned)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Home", "[public_handler] errMsg", err)
		return
	}

	vm := view.HomeVM{
		Site: h.site,
		Meta: view.Meta{
			Title:       h.site.Name,
			Description: h.site.Tagline,
			Canonical:   h.site.BaseURL + "/",
			OGType:      OGTypeWebsite,
		},
		//Intro:,
		RecentPosts: createSummary(posts, tags),
		RecentNotes: createSummary(notes, tags),
		TopTags:     topTags,
		PinnedPosts: createSummary(pinned, tags),
	}

	err = h.r.Render(w, http.StatusOK, "home", vm)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Home", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) Tags(w http.ResponseWriter, r *http.Request) {
	tags, err := h.tags.List(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Tags", "[public_handler] errMsg", err)
		return
	}

	ranked, err := h.rankedTags(r.Context(), tags)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Tags", "[public_handler] errMsg", err)
		return
	}

	vm := view.TagIndexVM{
		Site: h.site,
		Meta: view.Meta{
			Title:       "標籤",
			Description: "依照主題找尋文章",
			Canonical:   h.site.BaseURL + "/tags",
			OGType:      OGTypeWebsite,
			Breadcrumb: []view.Crumb{
				{
					Label: "標籤",
				},
			},
		},
		Tags: ranked,
	}

	err = h.r.Render(w, http.StatusOK, "tags", vm)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Tags", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) TagPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !store.ValidSlug(slug) {
		h.renderError(w, http.StatusNotFound, NotFoundMsg)
		return
	}

	tags, err := h.tags.List(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "TagPage", "[public_handler] errMsg", err)
		return
	}

	tagName, exists := slug, false
	for _, tag := range tags {
		if tag.Slug == slug {
			exists = true
			tagName = tag.Name
		}
	}

	if !exists {
		h.renderError(w, http.StatusNotFound, NotFoundMsg)
		return
	}

	cfg := listConfig{
		Kind:    "",
		Tag:     slug,
		Path:    "/tags/" + slug,
		Heading: tagName,
		Desc:    "紀錄踩過坑的，標籤總表。",
		Crumbs: []view.Crumb{
			{
				Label: "標籤",
				Href:  "/tags",
			},
			{
				Label: tagName,
			},
		},
		Active: &view.Tag{
			Slug: slug,
			Name: tagName,
		},
	}

	h.listPage(w, r, cfg, tags)
}

func (h *PublicHandler) rankedTags(ctx context.Context, all []store.Tag) ([]view.Tag, error) {

	var slugs []string
	for _, tag := range all {
		slugs = append(slugs, tag.Slug)
	}

	ts := tagViews(slugs, all)

	var top []view.Tag

	// 挑選熱門 tag 前 8 個
	for i := range ts {
		n, err := h.posts.CountPublished(ctx, "", ts[i].Slug)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			ts[i].Count = n
			top = append(top, ts[i])
		}
	}

	sort.SliceStable(top, func(a, b int) bool {
		prev, curr := top[a], top[b]
		if prev.Count > curr.Count {
			return true
		}
		return false
	})

	return top, nil
}

func (h *PublicHandler) About(w http.ResponseWriter, _ *http.Request) {
	vm := view.AboutVM{
		Site: h.site,
		Meta: view.Meta{
			Title:       "關於",
			Description: h.site.Tagline,
			Canonical:   h.site.BaseURL + "/about",
			OGType:      OGTypeWebsite,
			Breadcrumb: []view.Crumb{
				{
					Label: "關於",
				},
			},
		},
	}

	err := h.r.Render(w, http.StatusOK, "about", vm)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "About", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) Search(w http.ResponseWriter, _ *http.Request) {
	vm := view.SearchVM{
		Site: h.site,
		Meta: view.Meta{
			Title:       "搜尋",
			Description: "在瀏覽器內搜尋所有文章",
			Canonical:   h.site.BaseURL + "/search",
			OGType:      OGTypeWebsite,
			NoIndex:     true,
			Breadcrumb: []view.Crumb{
				{
					Label: "搜尋",
				},
			},
		},
	}

	err := h.r.Render(w, http.StatusOK, "search", vm)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Search", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) SearchIndex(w http.ResponseWriter, r *http.Request) {
	posts, err := h.posts.ListAllPublished(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "SearchIndex", "[public_handler] errMsg", err)
		return
	}

	tags, err := h.tags.List(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "SearchIndex", "[public_handler] errMsg", err)
		return
	}

	names := make(map[string]string, len(tags))
	for _, t := range tags {
		names[t.Slug] = t.Name
	}

	// 防止 slice 沒有建立的時候 JSON 解析為 null
	items := make([]view.SearchIndexItem, 0, len(posts))

	for _, post := range posts {
		itemTags := make([]view.SearchIndexTag, 0, len(post.TagSlugs))
		for _, slug := range post.TagSlugs {
			if name, exists := names[slug]; exists {
				itemTag := view.SearchIndexTag{
					Slug: slug,
					Name: name,
				}
				itemTags = append(itemTags, itemTag)
			}
		}

		kind := view.KindPost
		if len(strings.TrimSpace(post.Kind)) != 0 {
			kind = post.Kind
		}

		item := view.SearchIndexItem{
			Slug:       post.Slug,
			Kind:       kind,
			Title:      post.Title,
			Summary:    post.Summary,
			Tags:       itemTags,
			ReadingMin: post.ReadingMin,
			Text:       plainText(post.HTML, view.SearchTextMax),
		}

		if post.PublishedAt != nil {
			item.Date = post.PublishedAt.In(view.SiteZone).Format("2006-01-02")
		}

		items = append(items, item)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	err = json.NewEncoder(w).Encode(items)
	if err != nil {
		httpx.WriteErrLog("伺服器回應失敗", "SearchIndex", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) Robots(w http.ResponseWriter, _ *http.Request) {
	text := `User-agent: *
Allow: /
Disallow: /api/
Disallow: /search
Sitemap: %s/sitemap.xml
`

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	_, err := fmt.Fprintf(w, text, h.site.BaseURL)
	if err != nil {
		httpx.WriteErrLog("伺服器回應失敗", "Robots", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) Sitemap(w http.ResponseWriter, r *http.Request) {
	posts, err := h.posts.ListAllPublished(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Sitemap", "[public_handler] errMsg", err)
		return
	}

	var urls []sitemapURL

	urls = append(urls, sitemapURL{Loc: h.site.BaseURL + "/"})
	urls = append(urls, sitemapURL{Loc: h.site.BaseURL + "/posts"})
	urls = append(urls, sitemapURL{Loc: h.site.BaseURL + "/notes"})
	urls = append(urls, sitemapURL{Loc: h.site.BaseURL + "/tags"})
	urls = append(urls, sitemapURL{Loc: h.site.BaseURL + "/about"})

	used := map[string]bool{}
	for _, post := range posts {
		url := sitemapURL{
			Loc:     h.site.BaseURL + "/posts/" + post.Slug,
			Lastmod: post.UpdatedAt.UTC().Format("2006-01-02"),
		}
		urls = append(urls, url)
		// 篩選出有在使用的 tags
		for _, slug := range post.TagSlugs {
			used[slug] = true
		}
	}

	for _, slug := range slices.Sorted(maps.Keys(used)) {
		urls = append(urls, sitemapURL{Loc: h.site.BaseURL + "/tags/" + slug})
	}

	set := sitemapSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	}

	out, err := xml.Marshal(set)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "Sitemap", "[public_handler] errMsg", err)
		return
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)

	_, err = io.WriteString(w, xml.Header)
	if err != nil {
		httpx.WriteErrLog("伺服器回應失敗", "Sitemap", "[public_handler] errMsg", err)
		return
	}

	_, err = w.Write(out)
	if err != nil {
		httpx.WriteErrLog("伺服器回應失敗", "Sitemap", "[public_handler] errMsg", err)
		return
	}
}

func (h *PublicHandler) Register(mux *http.ServeMux) {

	mux.HandleFunc("GET /{$}", cached("public, s-maxage=600", h.Home))
	mux.HandleFunc("GET /posts", cached("public, s-maxage=600", h.Posts))
	mux.HandleFunc("GET /notes", cached("public, s-maxage=600", h.Notes))

	mux.HandleFunc("GET /posts/{slug}", cached("public, s-maxage=3600", h.Post))
	mux.HandleFunc("GET /tags", cached("public, s-maxage=3600", h.Tags))
	mux.HandleFunc("GET /tags/{slug}", cached("public, s-maxage=3600", h.TagPage))

	mux.HandleFunc("GET /about", cached("public, s-maxage=86400", h.About))
	mux.HandleFunc("GET /search", cached("public, s-maxage=86400", h.Search))

	// Google 爬蟲會呼叫
	mux.HandleFunc("GET /robots.txt", cached("public, s-maxage=86400", h.Robots))
	mux.HandleFunc("GET /sitemap.xml", cached("public, s-maxage=3600", h.Sitemap))

	// 搜尋功能，建立索引
	mux.HandleFunc("GET /search-index.json", cached("public, s-maxage=3600", h.SearchIndex))

	// 都找不到就會到 NotFound
	mux.HandleFunc("GET /", h.NotFound)
}

// WriteHeader 刻意去實現 ResponseWriter，複寫原始 Header 撰寫
func (c *cacheWriter) WriteHeader(code int) {
	switch code {
	case 200:
		c.Header().Set("Cache-Control", c.value)
	default:
		c.Header().Set("Cache-Control", "no-store")
	}
	c.ResponseWriter.WriteHeader(code)
}

// Open 處理靜態檔案，不允許請求整個目錄
func (n *NoDirFS) Open(name string) (fs.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}

	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}

	if fi.IsDir() {
		_ = f.Close()
		return nil, fs.ErrNotExist
	}

	return f, nil
}

func tagViews(slugs []string, all []store.Tag) []view.Tag {
	names := map[string]string{}
	for _, tag := range all {
		names[tag.Slug] = tag.Name
	}

	tags := make([]view.Tag, 0)

	for _, slug := range slugs {
		name := slug
		if tagName, exists := names[slug]; exists {
			name = tagName
		}
		tag := view.Tag{
			Name: name,
			Slug: slug,
		}
		tags = append(tags, tag)
	}

	return tags
}

func createDetail(post *store.Post, tags []view.Tag) (view.PostDetail, error) {
	var TOCs []view.TOCItem

	for _, toc := range post.TOC {
		tocItem := view.TOCItem{
			Level:  toc.Level,
			Text:   toc.Text,
			Anchor: toc.Anchor,
		}
		TOCs = append(TOCs, tocItem)
	}

	detail := view.PostDetail{
		Slug:       post.Slug,
		Kind:       post.Kind,
		Title:      post.Title,
		Summary:    post.Summary,
		Pinned:     post.Pinned,
		ReadingMin: post.ReadingMin,
		Tags:       tags,
		HTML:       post.HTML,
		HasCode:    post.HasCode,
		TOC:        TOCs,
	}

	if post.Cover != nil {
		image := view.Image{
			Alt:    post.Cover.Alt,
			URL:    post.Cover.URL,
			Height: post.Cover.Height,
			Width:  post.Cover.Width,
		}
		detail.Cover = &image
	}

	if post.PublishedAt == nil {
		return view.PostDetail{}, errors.New("publishedAt 為空")
	}

	detail.PublishedAt = *post.PublishedAt

	if post.UpdatedAt.Sub(*post.PublishedAt) > 24*time.Hour {
		detail.UpdatedAt = &post.UpdatedAt
	}

	return detail, nil
}

func createSummary(posts []store.Post, tags []store.Tag) []view.PostSummary {
	var viewSummaries []view.PostSummary

	for _, post := range posts {

		if post.PublishedAt == nil {
			httpx.WriteErrLog(
				"發布頁面缺少發佈時間",
				"createSummary",
				"[public_handler] errMsg",
				fmt.Errorf("發布時間缺少 id: %s", post.ID),
			)
			continue
		}

		summary := view.PostSummary{
			Slug:       post.Slug,
			Kind:       post.Kind,
			Title:      post.Title,
			Summary:    post.Summary,
			Tags:       tagViews(post.TagSlugs, tags),
			ReadingMin: post.ReadingMin,
			Pinned:     post.Pinned,
		}

		summary.PublishedAt = *post.PublishedAt

		if post.Cover != nil {
			image := view.Image{
				URL:    post.Cover.URL,
				Alt:    post.Cover.Alt,
				Width:  post.Cover.Width,
				Height: post.Cover.Height,
			}
			summary.Cover = &image
		}

		viewSummaries = append(viewSummaries, summary)
	}
	return viewSummaries
}

func pageURL(path string, n int) string {
	if n > 1 {
		path = path + "?page=" + strconv.Itoa(n)
	}
	return path
}

func StaticHandler(fsys fs.FS) http.Handler {
	files := &NoDirFS{fsys}
	server := http.FileServerFS(files)

	handler := cached("public, max-age=31536000, immutable", func(w http.ResponseWriter, r *http.Request) {
		server.ServeHTTP(w, r)
	})

	return handler
}

// 區塊標籤的結束標籤與 <br>：換成空格，前後的字才不會黏在一起
var blockTag = regexp.MustCompile(`(?i)</(p|h[1-6]|li|pre|blockquote|tr|div|ul|ol|table)>|<br\s*/?>`)

// 其餘所有標籤：直接去掉，不留空格
var anyTag = regexp.MustCompile(`<[^>]*>`)

// plainText 把 HTML 轉成讀者看到的純文字，最多 max 個字。
func plainText(s string, max int) string {
	s = blockTag.ReplaceAllString(s, " ")
	s = anyTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s) // 一定要在去標籤之後
	s = strings.Join(strings.Fields(s), " ")

	r := []rune(s)
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}
