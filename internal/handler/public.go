package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"cindle.dev/blog/internal/httpx"
	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
)

const (
	NotFoundMsg    = "這個頁面不存在，或是已經被我搬走了。"
	ServerErrorMsg = "伺服器出了點問題，請稍後再試。"
)

type publicPosts interface {
	GetPublishedBySlug(ctx context.Context, slug string) (*store.Post, error)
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
