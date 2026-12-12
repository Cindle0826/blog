package handler

// 5.9 ③ 的規格：GET /search-index.json
//
// 給 js/search.js 用的全站搜尋索引。欄位定義是 view.SearchIndexItem（欄位名由 internal/view 的
// search_index_test.go 鎖住），這裡驗的是 handler 怎麼把文章轉成它。
//
// ── 要新增的東西 ──────────────────────────────────────────
//
//	PublicHandler.SearchIndex；Register 多一行：
//	GET /search-index.json → cached(中, h.SearchIndex)        public, s-maxage=3600
//
// ── 回應 ───────────────────────────────────────────────────
// 200、Content-Type 以 application/json 開頭，內容是 []view.SearchIndexItem，
// 順序照 PostStore.ListAllPublished（新到舊）；沒有文章時是 []，不是 null。
// 草稿由 store 保證不會出現（跟 sitemap 一樣，handler 不用再過濾）。
//
// 每一篇：
//   - Slug、Title、Summary、ReadingMin：原樣帶入
//   - Kind：文章是 "post"、筆記是 "note"；store 的 Kind 是空字串時當作 "post"（跟列表頁一樣）
//   - Date：PublishedAt 換成 view.SiteZone（台北時間）後的 2006-01-02，要跟列表頁顯示的日期是同一天；PublishedAt 是 nil 就是 ""
//   - Tags：照文章 TagSlugs 的順序，每個 slug 去標籤庫（h.tags.List）找名稱，組成 {slug, name}；
//     標籤庫找不到的 slug 略過（那個標籤頁是 404，前端不能連過去）；沒有標籤時是 []，不是 null
//   - Text：把文章的 HTML 轉成「讀者看到的純文字」，最多 view.SearchTextMax 個字（rune，不是 byte）：
//     1. 區塊標籤（p、h1～h6、li、pre、blockquote、tr、div、ul、ol、table 的結束標籤，和 <br>）換成一個空格，
//     這樣 <p>甲</p><p>乙</p> 是「甲 乙」，不會黏在一起
//     2. 其他標籤（<strong>、<span>、<code>、<a> …）直接去掉，不留空格：
//     <strong>冷</strong>啟動 要是「冷啟動」，不然搜「冷啟動」會找不到；
//     程式碼被語法標示切成很多 <span>，去掉之後 fmt.Println 要還是 fmt.Println
//     3. 去標籤之後再把 HTML 實體還原（&lt; → <，&amp; → &），順序不能反過來：
//     文章裡寫的 &lt;b&gt; 是文字，還原後不能被當成標籤再去掉一次
//     4. 連續空白（含換行、tab）壓成一個空格，頭尾去掉
//     5. 超過 view.SearchTextMax 個字就從頭截到那個長度（用 rune 計算，中文不會被切壞）
//
// 失敗：ListAllPublished 或標籤庫 List 出錯 → 500，Cache-Control: no-store。
//
// 建議順序：空陣列 → 基本欄位 → 順序 → 標籤 → Date → Text 的各個案例 → 截斷 → 失敗。

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
)

// searchIndex 打 GET /search-index.json，確認 200 與 Content-Type 後解析。
func (e *pageEnv) searchIndex(t *testing.T) ([]view.SearchIndexItem, *httptest.ResponseRecorder) {
	t.Helper()
	rec := e.do(http.MethodGet, "/search-index.json")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /search-index.json = %d %q，預期 200", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q，預期以 application/json 開頭", ct)
	}
	var items []view.SearchIndexItem
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("不是合法的 JSON 陣列：%v\n%s", err, rec.Body.String())
	}
	return items, rec
}

func siPost(slug, html string) store.Post {
	published := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	return store.Post{Slug: slug, Kind: "post", Status: "published", Title: "標題 " + slug, HTML: html, PublishedAt: &published}
}

func TestSearchIndexEmpty(t *testing.T) {
	e := newPageEnv()
	items, rec := e.searchIndex(t)
	if len(items) != 0 {
		t.Errorf("沒有文章卻有 %d 筆", len(items))
	}
	if body := strings.TrimSpace(rec.Body.String()); body != "[]" {
		t.Errorf("沒有文章時 body = %q，預期 []（不是 null）", body)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, s-maxage=3600" {
		t.Errorf("Cache-Control = %q，預期 public, s-maxage=3600", cc)
	}
}

func TestSearchIndexFields(t *testing.T) {
	e := newPageEnv()
	published := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	e.posts.all = []store.Post{{
		Slug: "cloud-run-cold-start", Kind: "post", Status: "published",
		Title: "把 Cloud Run 冷啟動壓到 240ms", Summary: "scale-to-zero 很香",
		HTML:       "<p>內文</p>",
		TagSlugs:   []string{"go", "gcp"},
		ReadingMin: 11, PublishedAt: &published,
	}}
	items, _ := e.searchIndex(t)

	want := []view.SearchIndexItem{{
		Slug: "cloud-run-cold-start", Kind: "post",
		Title: "把 Cloud Run 冷啟動壓到 240ms", Summary: "scale-to-zero 很香",
		Tags:       []view.SearchIndexTag{{Slug: "go", Name: "Go"}, {Slug: "gcp", Name: "GCP"}},
		Date:       "2026-12-09",
		ReadingMin: 11,
		Text:       "內文",
	}}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("得到 %+v\n預期 %+v", items, want)
	}
}

func TestSearchIndexKind(t *testing.T) {
	e := newPageEnv()
	note := siPost("n", "")
	note.Kind = "note"
	noKind := siPost("k", "")
	noKind.Kind = "" // 舊資料沒有 kind：當文章
	e.posts.all = []store.Post{note, noKind}

	items, _ := e.searchIndex(t)
	if len(items) != 2 || items[0].Kind != "note" || items[1].Kind != "post" {
		t.Errorf("Kind = %+v，預期 note、post（空字串當 post）", items)
	}
}

func TestSearchIndexKeepsStoreOrder(t *testing.T) {
	e := newPageEnv()
	e.posts.all = []store.Post{siPost("c", ""), siPost("a", ""), siPost("b", "")}
	items, _ := e.searchIndex(t)
	var got []string
	for _, it := range items {
		got = append(got, it.Slug)
	}
	if !equalStrings(got, []string{"c", "a", "b"}) {
		t.Errorf("順序 = %v，預期照 store 回來的順序 c、a、b（不要自己重排）", got)
	}
}

func TestSearchIndexTags(t *testing.T) {
	e := newPageEnv() // 標籤庫：go → Go、gcp → GCP
	none := siPost("none", "")
	mixed := siPost("mixed", "")
	mixed.TagSlugs = []string{"gcp", "ghost", "go"} // ghost 標籤庫沒有：略過；其他照文章的順序
	e.posts.all = []store.Post{none, mixed}

	items, rec := e.searchIndex(t)
	if items[0].Tags == nil || len(items[0].Tags) != 0 {
		t.Errorf("沒有標籤時 Tags = %#v，預期空 slice", items[0].Tags)
	}
	if !strings.Contains(rec.Body.String(), `"tags":[]`) {
		t.Errorf("沒有標籤時 JSON 要是 \"tags\":[]，不是 null（前端直接 .map）：%s", rec.Body.String())
	}
	want := []view.SearchIndexTag{{Slug: "gcp", Name: "GCP"}, {Slug: "go", Name: "Go"}}
	if !reflect.DeepEqual(items[1].Tags, want) {
		t.Errorf("Tags = %+v，預期 %+v", items[1].Tags, want)
	}
}

func TestSearchIndexDate(t *testing.T) {
	// UTC 的 12/12 20:00 是台北的 12/13 04:00：日期要是台北那天，不是 UTC 那天
	utc := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	// 台北的 12/12 01:00 換成 UTC 是 12/11；時間帶著什麼時區進來，結果都該一樣
	taipei := time.Date(2026, 12, 12, 1, 0, 0, 0, view.SiteZone)
	nilDate := siPost("nil", "")
	nilDate.PublishedAt = nil
	a, b := siPost("utc", ""), siPost("taipei", "")
	a.PublishedAt = &utc
	b.PublishedAt = &taipei

	e := newPageEnv()
	e.posts.all = []store.Post{a, b, nilDate}
	items, _ := e.searchIndex(t)
	if items[0].Date != "2026-12-13" {
		t.Errorf("UTC 12/12 20:00 的 Date = %q，預期 2026-12-13（台北時間的日期）", items[0].Date)
	}
	if items[1].Date != "2026-12-12" {
		t.Errorf("台北 12/12 01:00 的 Date = %q，預期 2026-12-12", items[1].Date)
	}
	if items[2].Date != "" {
		t.Errorf("PublishedAt 是 nil 時 Date = %q，預期空字串", items[2].Date)
	}
}

// 把 HTML 轉成純文字的各種案例。
func TestSearchIndexText(t *testing.T) {
	tests := []struct {
		name, html, want string
	}{
		{"區塊標籤之間補空格", "<h2>標題</h2><p>甲</p><p>乙</p>", "標題 甲 乙"},
		{"行內標籤不留空格", "<p>在 <strong>冷</strong>啟動 的時候</p>", "在 冷啟動 的時候"},
		{"程式碼的語法標示 span 去掉後不斷開", `<pre><code class="language-go"><span class="nx">fmt</span><span class="p">.</span><span class="nf">Println</span>()</code></pre>`, "fmt.Println()"},
		{"br 換成空格", "<p>第一行<br>第二行<br/>第三行</p>", "第一行 第二行 第三行"},
		{"列表", "<ul><li>甲</li><li>乙</li></ul>", "甲 乙"},
		{"連結只留文字", `<p>見 <a href="/posts/x" title="不要這段">這篇</a>。</p>`, "見 這篇。"},
		{"HTML 實體還原", "<p>1 &lt; 2 &amp;&amp; 3 &gt; 2</p>", "1 < 2 && 3 > 2"},
		{"還原後的 < > 不能再被當成標籤去掉", "<p>&lt;b&gt;粗體&lt;/b&gt;</p>", "<b>粗體</b>"},
		{"換行與連續空白壓成一個空格", "<p>甲\n\n   乙\t\t丙</p>\n", "甲 乙 丙"},
		{"沒有 HTML", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newPageEnv()
			e.posts.all = []store.Post{siPost("a", tt.html)}
			items, _ := e.searchIndex(t)
			if items[0].Text != tt.want {
				t.Errorf("Text = %q\n預期   %q", items[0].Text, tt.want)
			}
		})
	}
}

func TestSearchIndexTextTruncated(t *testing.T) {
	long := strings.Repeat("字", view.SearchTextMax+500) // 中文，一個字 3 bytes：用 rune 算才不會切壞
	e := newPageEnv()
	e.posts.all = []store.Post{siPost("a", "<p>"+long+"</p>")}
	items, _ := e.searchIndex(t)

	got := []rune(items[0].Text)
	if len(got) != view.SearchTextMax {
		t.Errorf("Text 有 %d 個字，預期剛好 %d", len(got), view.SearchTextMax)
	}
	if strings.ContainsRune(items[0].Text, '�') {
		t.Error("Text 裡有 U+FFFD：從 byte 中間切斷了中文")
	}

	// 剛好等於上限的不能被截
	exact := strings.Repeat("字", view.SearchTextMax)
	e.posts.all = []store.Post{siPost("b", "<p>"+exact+"</p>")}
	items, _ = e.searchIndex(t)
	if items[0].Text != exact {
		t.Errorf("剛好 %d 個字不該被改動，得到 %d 個字", view.SearchTextMax, len([]rune(items[0].Text)))
	}
}

func TestSearchIndexErrors(t *testing.T) {
	tests := []struct {
		name  string
		setup func(e *pageEnv)
	}{
		{"文章查詢失敗", func(e *pageEnv) { e.posts.allErr = errors.New("boom") }},
		{"標籤查詢失敗", func(e *pageEnv) { e.tags.err = errors.New("boom") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newPageEnv()
			e.posts.all = []store.Post{siPost("a", "")}
			tt.setup(e)
			rec := e.do(http.MethodGet, "/search-index.json")
			if rec.Code != http.StatusInternalServerError {
				t.Errorf("狀態碼 = %d，預期 500", rec.Code)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q，預期 no-store（不能讓 CDN 存下錯誤）", cc)
			}
		})
	}
}
