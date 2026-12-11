package handler

// 2A.3 接線的規格：存檔時 handler 要呼叫 markdown.Render，
// 把 html、toc、readingMin、hasCode 一起交給 store。
//
// 要先在 store 加的東西（測試依賴這個名字與欄位）：
//
//	type Rendered struct {
//		HTML       string
//		TOC        []TOCItem
//		ReadingMin int
//		HasCode    bool
//	}
//
//	type PostPatch struct {
//		...
//		Rendered *Rendered // 只有 Markdown 有改時才有值
//	}
//
// Create 不用新型別：store.Post 本來就有這四個欄位，handler 直接填。
//
// 為什麼是指標：handler 用 `patch == (store.PostPatch{})` 判斷「沒有要更新的欄位」，
// struct 要能比較，所以 PostPatch 裡不能放 slice，只能放指標。

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// jsonString 把字串轉成 JSON 字串字面值（含引號與跳脫），用來組請求 body。
func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

const renderSample = "## 問題從哪來\n\n內文一段。\n\n```go\nfmt.Println(1)\n```\n"

func TestCreateRendersMarkdown(t *testing.T) {
	f := &fakeStore{}
	body := `{"title":"T","markdown":` + jsonString(renderSample) + `}`
	rec := do(t, f, "POST", "/posts", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("狀態碼 = %d；body = %s", rec.Code, rec.Body.String())
	}

	got := f.created
	if !strings.Contains(got.HTML, `id="問題從哪來"`) {
		t.Errorf("HTML 應該是渲染後的結果，實際：%q", got.HTML)
	}
	if len(got.TOC) != 1 || got.TOC[0].Text != "問題從哪來" || got.TOC[0].Level != 2 {
		t.Errorf("TOC = %+v，預期 1 項 h2「問題從哪來」", got.TOC)
	}
	if !got.HasCode {
		t.Error("有程式碼區塊，HasCode 應為 true")
	}
	if got.ReadingMin < 1 {
		t.Errorf("ReadingMin = %d，至少 1", got.ReadingMin)
	}
	// 原文要原樣保留，渲染結果是另外存的
	if got.Markdown != renderSample {
		t.Errorf("Markdown 被改動了：%q", got.Markdown)
	}
}

// 沒送 markdown 的草稿也照常渲染（空字串），ReadingMin 至少 1，
// 這樣 html 欄位永遠是「跟 markdown 對得上的結果」，不會有第三種狀態。
func TestCreateWithoutMarkdownStillRenders(t *testing.T) {
	f := &fakeStore{}
	rec := do(t, f, "POST", "/posts", `{"title":"只有標題"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("狀態碼 = %d；body = %s", rec.Code, rec.Body.String())
	}
	got := f.created
	if strings.TrimSpace(got.HTML) != "" || len(got.TOC) != 0 || got.HasCode {
		t.Errorf("空內文不該有 HTML/TOC/HasCode：%+v", got)
	}
	if got.ReadingMin != 1 {
		t.Errorf("ReadingMin = %d，預期 1", got.ReadingMin)
	}
}

func TestUpdateMarkdownRenders(t *testing.T) {
	f := &fakeStore{updateRet: samplePost()}
	body := `{"markdown":` + jsonString(renderSample) + `}`
	rec := do(t, f, "PATCH", "/posts/"+testID, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d；body = %s", rec.Code, rec.Body.String())
	}

	p := f.updatePatch
	if p.Markdown == nil || *p.Markdown != renderSample {
		t.Errorf("patch.Markdown 應為原文，實際 %v", deref(p.Markdown))
	}
	if p.Rendered == nil {
		t.Fatal("Markdown 有改，patch.Rendered 應該有值")
	}
	r := p.Rendered
	if !strings.Contains(r.HTML, `id="問題從哪來"`) {
		t.Errorf("Rendered.HTML 應該是渲染後的結果，實際：%q", r.HTML)
	}
	if len(r.TOC) != 1 || r.TOC[0].Text != "問題從哪來" {
		t.Errorf("Rendered.TOC = %+v", r.TOC)
	}
	if !r.HasCode || r.ReadingMin < 1 {
		t.Errorf("HasCode/ReadingMin = %v/%d", r.HasCode, r.ReadingMin)
	}
}

// 把內文清空也是「Markdown 有改」：舊的 html 一定要跟著清掉，
// 否則公開頁會繼續顯示已經刪掉的內容。
func TestUpdateEmptyMarkdownRendersEmpty(t *testing.T) {
	f := &fakeStore{updateRet: samplePost()}
	rec := do(t, f, "PATCH", "/posts/"+testID, `{"markdown":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d；body = %s", rec.Code, rec.Body.String())
	}
	r := f.updatePatch.Rendered
	if r == nil {
		t.Fatal("清空內文也要重算，patch.Rendered 不該是 nil")
	}
	if strings.TrimSpace(r.HTML) != "" || len(r.TOC) != 0 || r.HasCode || r.ReadingMin != 1 {
		t.Errorf("清空後應為空結果：%+v", r)
	}
}

// 沒改 markdown 就不重算：省一次渲染，也避免把舊文章的 html 用同樣結果重寫一遍。
func TestUpdateWithoutMarkdownDoesNotRender(t *testing.T) {
	f := &fakeStore{updateRet: samplePost()}
	rec := do(t, f, "PATCH", "/posts/"+testID, `{"title":"只改標題","pinned":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d；body = %s", rec.Code, rec.Body.String())
	}
	if f.updatePatch.Rendered != nil {
		t.Errorf("沒送 markdown 時 patch.Rendered 應為 nil，實際 %+v", f.updatePatch.Rendered)
	}
}

// 渲染結果只存、不回傳：契約的完整物件沒有 html、toc（既有的 assertDetail 已經檢查欄位）。
func TestUpdateResponseHasNoRenderedFields(t *testing.T) {
	f := &fakeStore{updateRet: samplePost()}
	rec := do(t, f, "PATCH", "/posts/"+testID, `{"markdown":"## x"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("狀態碼 = %d；body = %s", rec.Code, rec.Body.String())
	}
	m := decodeMap(t, rec)
	for _, k := range []string{"html", "toc", "readingMin", "hasCode"} {
		if _, ok := m[k]; ok {
			t.Errorf("回應不該有 %q 欄位", k)
		}
	}
}
