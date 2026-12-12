package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
)

type publicPosts interface {
	GetPublishedBySlug(ctx context.Context, slug string) (*store.Post, error)
	ListPublished(ctx context.Context, kind, tag string, page, perPage int) ([]store.Post, error)
	CountPublished(ctx context.Context, kind, tag string) (int, error)
}

type publicTags interface {
	List(ctx context.Context) ([]store.Tag, error)
}

type pageRenderer interface {
	Render(w http.ResponseWriter, status int, page string, data any) error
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
		OGType:      "article",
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
	h.listPage(w, r, "post", "/posts", "所有文章", "技術筆記、踩坑紀錄，還有一些雜念。")
}

func (h *PublicHandler) Notes(w http.ResponseWriter, r *http.Request) {
	h.listPage(w, r, "note", "/notes", "知識庫", "整理過、會持續更新的長青內容。")
}

func (h *PublicHandler) listPage(w http.ResponseWriter, r *http.Request, kind, path, heading, desc string) {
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

	total, err := h.posts.CountPublished(r.Context(), kind, "")
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	totalPage := max((total+PerPage-1)/PerPage, 1)

	if page > totalPage {
		h.renderError(w, http.StatusNotFound, NotFoundMsg)
		return
	}

	tags, err := h.tags.List(r.Context())
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	posts, err := h.posts.ListPublished(r.Context(), kind, "", page, PerPage)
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
		nextUrl = pageURL(path, page+1)
	}
	pagination.NextURL = nextUrl

	if page > 1 {
		prevUrl = pageURL(path, page-1)
	}
	pagination.PrevURL = prevUrl

	meta := view.Meta{
		Title:       heading,
		Description: desc,
		Canonical:   h.site.BaseURL + pageURL(path, page),
		OGType:      "website",
		Breadcrumb: []view.Crumb{
			{
				Label: heading,
			},
		},
	}

	vm := view.ListVM{
		Site:        h.site,
		Meta:        meta,
		Heading:     heading,
		Description: desc,
		Posts:       viewSummaries,
		Pagination:  pagination,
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
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	var slugs []string
	for _, tag := range tags {
		slugs = append(slugs, tag.Slug)
	}

	ts := tagViews(slugs, tags)

	var top []view.Tag

	// 挑選熱門 tag 前 8 個
	for i := range ts {
		n, err := h.posts.CountPublished(r.Context(), "", ts[i].Slug)
		if err != nil {
			h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
			httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
			return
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

	topTags := top
	if len(top) > 8 {
		topTags = top[:8]
	}

	posts, err := h.posts.ListPublished(r.Context(), "post", "", 1, 5)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	notes, err := h.posts.ListPublished(r.Context(), "note", "", 1, 5)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listPage", "[public_handler] errMsg", err)
		return
	}

	vm := view.HomeVM{
		Site: h.site,
		Meta: view.Meta{
			Title:       h.site.Name,
			Description: h.site.Tagline,
			Canonical:   h.site.BaseURL + "/",
			OGType:      "website",
		},
		//Intro:,
		RecentPosts: createSummary(posts, tags),
		RecentNotes: createSummary(notes, tags),
		TopTags:     topTags,
	}

	err = h.r.Render(w, http.StatusOK, "home", vm)
	if err != nil {
		h.renderError(w, http.StatusInternalServerError, ServerErrorMsg)
		httpx.WriteErrLog("伺服器回應失敗", "listpage", "[public_handler] errMsg", err)
		return
	}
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
