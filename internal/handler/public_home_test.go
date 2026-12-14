package handler

// 2A.5 第四步的規格：GET /（首頁）。
//
// 你要寫的東西（internal/handler/public.go）：
//
//	func (h *PublicHandler) Home(w http.ResponseWriter, r *http.Request)
//
// publicPosts、publicTags 介面不用再加方法：首頁用的還是 ListPublished、CountPublished、tags.List。
//
// 首頁要交給模板 "home" 一個 view.HomeVM：
//
//	RecentPosts  最新 5 篇文章   ← ListPublished(ctx, "post", "", 1, 5)
//	RecentNotes  最新 5 則筆記   ← ListPublished(ctx, "note", "", 1, 5)
//	TopTags      熱門標籤，最多 8 個
//	Intro        這一步留空（About 頁決定內容來源之後再補，步驟 ⑥）
//
// 轉換 store.Post → view.PostSummary 的規則跟列表頁完全一樣（封面、標籤名稱、略過沒有 PublishedAt 的），
// 建議把它抽成一個函式讓 ③ ④ ⑤ 共用，不要複製貼上第三份。
//
// 熱門標籤：
//  1. tags.List 只呼叫一次
//  2. 對每個標籤呼叫 CountPublished(ctx, "", slug)，kind 傳空字串（文章與筆記合併計算）
//  3. 文章數是 0 的不顯示
//  4. 依文章數由多到少排；一樣多的維持 tags.List 的順序（用 sort.SliceStable 或 slices.SortStableFunc）
//  5. 最多取 8 個，Count 要填進 view.Tag
//
// 這一頁的 Meta 跟其他頁不同：
//   - Title 填站名（og:title 不能是空的；模板的 pageTitle 看到站名會改顯示「站名 · 踩坑筆記」，不會變成「Cindle · Cindle」）
//   - Description 用 Site.Tagline
//   - Canonical = BaseURL + "/"
//   - 沒有 Breadcrumb（模板自己補首頁，首頁本身不需要）
//
// 沒有任何文章也要回 200（空的首頁還是首頁）；任何一個查詢失敗 → 500。
//
// 建議順序：Success → Meta → TopTags → Empty → SkipsPostWithoutPublishedAt → Errors → RenderFails。
//
// ── 置頂（2026-12-13 加，12-15 改成多篇）─────────────────────────────
// 首頁多一個「置頂」區塊，列出所有置頂的文章與筆記（最多 HomePinned 篇），
// 所以 view.HomeVM 多了 PinnedPosts（[]view.PostSummary，最新在前）；主按鈕用第一筆，模板會處理。
//
//  1. handler 包加常數 HomePinned = 3（跟 HomeRecent、HomeTopTags 放一起）
//  2. publicPosts 介面加一個方法：ListPinned(ctx, limit int) ([]store.Post, error)
//     回「已發佈、pinned == true 的文章或筆記（不分 kind）」，最新發布的在前，最多 limit 篇。
//     沒有置頂 → 空的 slice、nil error（不是 ErrNotFound：沒有置頂是正常情況）。
//     store 那邊的規格在 posts_emulator_test.go 的 TestListPinned
//  3. Home 呼叫一次 ListPinned(ctx, HomePinned)：
//     - 回來的轉成 PinnedPosts，轉換規則跟 RecentPosts 一樣（createSummary 直接用），順序不變
//     - 空的 → PinnedPosts 長度 0，照常 200（大多數時候都是這樣）
//     - 其中沒有 PublishedAt 的（資料有問題）→ createSummary 會跳過，其他的照常顯示
//     - 查詢失敗 → 500，訊息不能洩漏內部錯誤（跟其他查詢一樣）
//  4. 原本的查詢不變：還是 ListPublished 兩次（post、note），ListPinned 不算在那兩次裡
//
// 順序建議：Pinned → NoPinned → PinnedWithoutPublishedAt → 把 Errors 的新案例打開。

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
)

func (e *pageEnv) getHome() *httptest.ResponseRecorder {
	h := NewPublicHandler(e.posts, e.tags, e.r, pageSite)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.Home)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec
}

func (e *pageEnv) homeVM(t *testing.T) view.HomeVM {
	t.Helper()
	if e.r.page != "home" || e.r.status != http.StatusOK {
		t.Fatalf("渲染 %q、狀態碼 %d，預期 home、200", e.r.page, e.r.status)
	}
	vm, ok := e.r.data.(view.HomeVM)
	if !ok {
		t.Fatalf("交給模板的是 %T，預期 view.HomeVM", e.r.data)
	}
	return vm
}

// homeEnv：兩篇文章、一則筆記，標籤 go 有 3 篇、gcp 有 1 篇。
func homeEnv() *pageEnv {
	e := newPageEnv()
	e.posts.listByKind = map[string][]store.Post{
		"post": {listPost("a", "post", 1), listPost("b", "post", 5)},
		"note": {listPost("n1", "note", 2)},
	}
	e.posts.countByTag = map[string]int{"go": 3, "gcp": 1}
	return e
}

func TestPublicHomeSuccess(t *testing.T) {
	e := homeEnv()
	rec := e.getHome()
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}

	// 查詢：文章與筆記各查一次，都是第 1 頁、每頁 5 筆、不篩標籤
	want := map[string]bool{"post": false, "note": false}
	for _, c := range e.posts.listCalls {
		if c.tag != "" || c.page != 1 || c.per != 5 {
			t.Errorf("ListPublished 參數 = %+v，預期第 1 頁、每頁 5、tag 空", c)
		}
		if _, ok := want[c.kind]; !ok || want[c.kind] {
			t.Errorf("不預期的查詢或重複查詢 kind=%q", c.kind)
		}
		want[c.kind] = true
	}
	if !want["post"] || !want["note"] || len(e.posts.listCalls) != 2 {
		t.Errorf("要剛好查 post 與 note 各一次：%+v", e.posts.listCalls)
	}

	vm := e.homeVM(t)
	if vm.Site.BaseURL != pageSite.BaseURL {
		t.Errorf("Site = %+v", vm.Site)
	}
	if vm.Intro != "" {
		t.Errorf("Intro 這一步留空：%q", vm.Intro)
	}

	if len(vm.RecentPosts) != 2 || vm.RecentPosts[0].Slug != "a" || vm.RecentPosts[1].Slug != "b" {
		t.Fatalf("RecentPosts 要照 store 給的順序：%+v", vm.RecentPosts)
	}
	if len(vm.RecentNotes) != 1 || vm.RecentNotes[0].Slug != "n1" || vm.RecentNotes[0].Kind != "note" {
		t.Fatalf("RecentNotes = %+v", vm.RecentNotes)
	}
	p := vm.RecentPosts[0]
	if p.Title != "標題 a" || p.Summary != "摘要 a" || p.ReadingMin != 5 || !p.Pinned {
		t.Errorf("基本欄位不對：%+v", p)
	}
	if p.Cover == nil || *p.Cover != (view.Image{URL: "/images/c.webp", Alt: "封面", Width: 800, Height: 450}) {
		t.Errorf("Cover = %+v", p.Cover)
	}
	if len(p.Tags) != 1 || p.Tags[0] != (view.Tag{Slug: "go", Name: "Go"}) {
		t.Errorf("文章上的 Tags = %+v（要換成名稱，Count 不用填）", p.Tags)
	}
}

func TestPublicHomeMeta(t *testing.T) {
	e := homeEnv()
	e.getHome()
	m := e.homeVM(t).Meta
	if m.Title != pageSite.Name {
		t.Errorf("Title = %q，預期站名 %q", m.Title, pageSite.Name)
	}
	if m.Description != pageSite.Tagline {
		t.Errorf("Description = %q，預期 Site.Tagline", m.Description)
	}
	if m.Canonical != "https://cindle.dev/" {
		t.Errorf("Canonical = %q", m.Canonical)
	}
	if m.OGType != "website" || m.NoIndex {
		t.Errorf("OGType/NoIndex = %q/%v", m.OGType, m.NoIndex)
	}
	if len(m.Breadcrumb) != 0 {
		t.Errorf("首頁沒有麵包屑：%+v", m.Breadcrumb)
	}
}

func TestPublicHomeTopTags(t *testing.T) {
	e := homeEnv()
	e.getHome()
	got := e.homeVM(t).TopTags
	want := []view.Tag{{Slug: "go", Name: "Go", Count: 3}, {Slug: "gcp", Name: "GCP", Count: 1}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("TopTags = %+v，預期 %+v", got, want)
	}
	// tags.List 查一次；每個標籤各數一次，kind 傳空字串
	if len(e.posts.countCalls) != 2 {
		t.Fatalf("CountPublished 呼叫 %d 次，預期每個標籤 1 次：%+v", len(e.posts.countCalls), e.posts.countCalls)
	}
	for _, c := range e.posts.countCalls {
		if c.kind != "" || c.tag == "" {
			t.Errorf("CountPublished 參數 = %+v，預期 kind 空、tag 有值", c)
		}
	}
}

func TestPublicHomeTopTagsRankingAndLimit(t *testing.T) {
	e := newPageEnv()
	e.tags.tags = nil
	e.posts.countByTag = map[string]int{}
	// t0..t9 共 10 個標籤。t0 沒有文章；其餘數量依序是 1,2,3,3,5,5,7,8,9。
	counts := []int{0, 1, 2, 3, 3, 5, 5, 7, 8, 9}
	for i, n := range counts {
		slug := fmt.Sprintf("t%d", i)
		e.tags.tags = append(e.tags.tags, store.Tag{Slug: slug, Name: strings.ToUpper(slug)})
		e.posts.countByTag[slug] = n
	}
	e.getHome()
	got := e.homeVM(t).TopTags

	// 多 → 少；一樣多的照 tags.List 的順序（t3 在 t4 前、t5 在 t6 前）；沒有 t0；最多 8 個
	wantSlugs := []string{"t9", "t8", "t7", "t5", "t6", "t3", "t4", "t2"}
	if len(got) != 8 {
		t.Fatalf("TopTags 有 %d 個，預期 8：%+v", len(got), got)
	}
	for i, s := range wantSlugs {
		if got[i].Slug != s || got[i].Count != counts[s[1]-'0'] {
			t.Errorf("TopTags[%d] = %+v，預期 slug=%s", i, got[i], s)
		}
	}
}

func TestPublicHomeNoTags(t *testing.T) {
	e := homeEnv()
	e.tags.tags = nil
	rec := e.getHome()
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	if got := e.homeVM(t).TopTags; len(got) != 0 {
		t.Errorf("沒有任何標籤：%+v", got)
	}
}

func TestPublicHomeEmpty(t *testing.T) {
	e := newPageEnv()
	rec := e.getHome()
	if rec.Code != http.StatusOK {
		t.Fatalf("空的首頁不是錯誤，狀態碼 = %d", rec.Code)
	}
	vm := e.homeVM(t)
	if len(vm.RecentPosts) != 0 || len(vm.RecentNotes) != 0 || len(vm.TopTags) != 0 {
		t.Errorf("都該是空的：%+v", vm)
	}
}

func TestPublicHomeSkipsPostWithoutPublishedAt(t *testing.T) {
	e := homeEnv()
	bad := listPost("bad", "post", 1)
	bad.PublishedAt = nil
	e.posts.listByKind["post"] = []store.Post{listPost("a", "post", 1), bad, listPost("b", "post", 3)}
	e.getHome()
	got := e.homeVM(t).RecentPosts
	if len(got) != 2 || got[0].Slug != "a" || got[1].Slug != "b" {
		t.Errorf("RecentPosts = %+v", got)
	}
}

func TestPublicHomePinned(t *testing.T) {
	e := homeEnv()
	// 置頂的可以是筆記，也可以比最新 5 篇都舊；store 已經排好序，handler 不要重排
	e.posts.pinned = []store.Post{listPost("new-pin", "note", 40), listPost("old-pin", "post", 90)}
	rec := e.getHome()
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	if HomePinned != 3 {
		t.Errorf("HomePinned = %d，預期 3", HomePinned)
	}
	if len(e.posts.pinnedLimits) != 1 || e.posts.pinnedLimits[0] != HomePinned {
		t.Errorf("ListPinned 的 limit = %v，預期只呼叫一次、limit 是 HomePinned", e.posts.pinnedLimits)
	}

	vm := e.homeVM(t)
	got := vm.PinnedPosts
	if len(got) != 2 || got[0].Slug != "new-pin" || got[1].Slug != "old-pin" {
		t.Fatalf("PinnedPosts = %+v，預期 [new-pin old-pin]（順序照 store 回來的）", got)
	}
	if got[0].Kind != "note" || got[0].Title != "標題 new-pin" {
		t.Errorf("PinnedPosts[0] = %+v", got[0])
	}
	if len(got[0].Tags) != 1 || got[0].Tags[0] != (view.Tag{Slug: "go", Name: "Go"}) {
		t.Errorf("PinnedPosts 的 Tags 要換成名稱：%+v", got[0].Tags)
	}

	// 其他的不受影響：還是最新 5 篇、不會把置頂的混進去
	if len(vm.RecentPosts) != 2 || len(vm.RecentNotes) != 1 || len(e.posts.listCalls) != 2 {
		t.Errorf("最新文章與筆記要照舊：posts=%d notes=%d listCalls=%d",
			len(vm.RecentPosts), len(vm.RecentNotes), len(e.posts.listCalls))
	}
}

func TestPublicHomeNoPinned(t *testing.T) {
	e := homeEnv() // pinned 是 nil → fake 回空的
	rec := e.getHome()
	if rec.Code != http.StatusOK {
		t.Fatalf("沒有置頂不是錯誤，狀態碼 = %d", rec.Code)
	}
	if len(e.posts.pinnedLimits) != 1 {
		t.Errorf("ListPinned 呼叫了 %d 次，預期 1 次", len(e.posts.pinnedLimits))
	}
	if got := e.homeVM(t).PinnedPosts; len(got) != 0 {
		t.Errorf("沒有置頂，PinnedPosts 要是空的：%+v", got)
	}
}

func TestPublicHomePinnedWithoutPublishedAt(t *testing.T) {
	e := homeEnv()
	bad := listPost("bad", "post", 1)
	bad.PublishedAt = nil
	e.posts.pinned = []store.Post{listPost("ok-1", "post", 5), bad, listPost("ok-2", "note", 9)}
	rec := e.getHome()
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d", rec.Code)
	}
	got := e.homeVM(t).PinnedPosts
	if len(got) != 2 || got[0].Slug != "ok-1" || got[1].Slug != "ok-2" {
		t.Errorf("沒有 PublishedAt 的要跳過、其他照常：%+v", got)
	}
}

func TestPublicHomeErrors(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *pageEnv)
	}{
		{"列表查詢失敗", func(e *pageEnv) { e.posts.listErr = errors.New("list-secret") }},
		{"標籤計數失敗", func(e *pageEnv) { e.posts.countErr = errors.New("count-secret") }},
		{"標籤查詢失敗", func(e *pageEnv) { e.tags.err = errors.New("tags-secret") }},
		{"置頂查詢失敗", func(e *pageEnv) { e.posts.pinnedErr = errors.New("pinned-secret") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := homeEnv()
			c.setup(e)
			rec := e.getHome()
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
			}
			vm := e.errorVM(t, 500)
			if vm.Message == "" || strings.Contains(vm.Message, "secret") {
				t.Errorf("Message = %q", vm.Message)
			}
		})
	}
}

func TestPublicHomeRenderFails(t *testing.T) {
	e := homeEnv()
	e.r.err = errors.New("template boom")
	rec := e.getHome()
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("狀態碼 = %d，預期 500", rec.Code)
	}
}
