// Command preview 是「只給開發用」的假資料伺服器。
//
// 它存在的理由：前端（模板 + CSS）和後端（Firestore + handler）要能平行開工。
// 這支程式用寫死的假資料把每一頁都渲染出來，所以在 internal/store 還沒寫好之前，
// 畫面就可以先做到定案。
//
// 它同時也是模板的煙霧測試——模板語法打錯、欄位名稱拼錯，這裡會馬上炸出來。
//
// 用法：
//
//	go run ./cmd/preview          # http://localhost:8080
//	BLOG_DEV=1 go run ./cmd/preview   # 改模板不用重啟
//
// ⚠️ 這支程式不會進 Docker image（Dockerfile 只 build ./cmd/server）。
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"cindle.dev/blog/internal/view"
)

const baseURL = "http://localhost:8080"

func main() {
	site := fixtureSite()

	r, err := view.NewRenderer(site)
	if err != nil {
		log.Fatalf("模板載入失敗: %v", err)
	}
	log.Printf("已載入頁面模板: %v", r.Pages())

	mux := http.NewServeMux()

	// 靜態資源直接從磁碟服務，改了 CSS 重新整理就看得到
	mux.Handle("GET /static/", http.StripPrefix("/static/",
		http.FileServer(http.Dir("web/static"))))

	mux.HandleFunc("GET /{$}", page(r, "home", func() any { return fixtureHome(site) }))
	mux.HandleFunc("GET /posts", page(r, "list", func() any {
		return fixtureList(site, "所有文章", "技術筆記、踩坑紀錄，還有一些雜念。", "/posts")
	}))
	mux.HandleFunc("GET /notes", page(r, "list", func() any {
		return fixtureList(site, "知識庫", "整理過、會持續更新的長青內容。", "/notes")
	}))
	mux.HandleFunc("GET /tags", page(r, "tags", func() any { return fixtureTags(site) }))
	mux.HandleFunc("GET /about", page(r, "about", func() any { return fixtureAbout(site) }))
	mux.HandleFunc("GET /search", page(r, "search", func() any { return fixtureSearch(site) }))
	mux.HandleFunc("GET /search-index.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(fixtureSearchIndex())
	})

	// 改版方向並排比較頁，只有預覽伺服器有
	registerDirections(mux, site)

	mux.HandleFunc("GET /posts/{slug}", func(w http.ResponseWriter, req *http.Request) {
		render(w, r, http.StatusOK, "post", fixturePost(site, req.PathValue("slug")))
	})
	mux.HandleFunc("GET /tags/{slug}", func(w http.ResponseWriter, req *http.Request) {
		slug := req.PathValue("slug")
		render(w, r, http.StatusOK, "list", fixtureList(site, titleCase(slug), "", "/tags/"+slug))
	})

	// 其他路徑一律 404，順便把錯誤頁也做出來
	mux.HandleFunc("GET /", func(w http.ResponseWriter, req *http.Request) {
		render(w, r, http.StatusNotFound, "error", fixtureError(site))
	})

	addr := ":" + envOr("PORT", "8080")
	log.Printf("預覽伺服器啟動 → http://localhost%s", addr)
	log.Printf("時間線原型 → http://localhost%s/directions", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

// page 把「產生假資料 → 渲染」包成 handler。
func page(r *view.Renderer, name string, build func() any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		render(w, r, http.StatusOK, name, build())
	}
}

// render 渲染模板；失敗時回 500 並把錯誤印出來，預覽時才看得到哪裡壞了。
func render(w http.ResponseWriter, r *view.Renderer, status int, name string, data any) {
	if err := r.Render(w, status, name, data); err != nil {
		log.Printf("渲染 %s 失敗: %v", name, err)
		http.Error(w, "render error: "+err.Error(), http.StatusInternalServerError)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// titleCase 只是預覽用的簡易首字大寫；正式站的 tag 顯示名稱由 Firestore 直接存。
func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func daysAgo(n int) time.Time {
	return time.Now().AddDate(0, 0, -n).Truncate(time.Hour)
}
