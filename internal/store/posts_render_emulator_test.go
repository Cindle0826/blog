package store

// 2A.3：store.Update 要把 PostPatch.Rendered 的四個值寫進 Firestore。
// handler 的測試用假 store，看不到「真的有沒有寫進去」，這裡補上。
// 跑法見 posts_emulator_test.go 最上面（需要 Firestore 模擬器）。

import (
	"slices"
	"testing"
)

func sampleRendered() *Rendered {
	return &Rendered{
		HTML:       `<h2 id="問題從哪來">問題從哪來</h2>`,
		TOC:        []TOCItem{{Level: 2, Text: "問題從哪來", Anchor: "問題從哪來"}},
		ReadingMin: 3,
		HasCode:    true,
	}
}

func TestUpdateWritesRendered(t *testing.T) {
	s, c := newTestStore(t)
	p := mustCreate(t, s, Post{Title: "x", Markdown: "舊內文"})
	keysBefore := sortedKeys(rawDoc(t, c, p.ID))

	got, err := s.Update(ctx, p.ID, PostPatch{
		Markdown: ptr("## 問題從哪來"),
		Rendered: sampleRendered(),
	})
	if err != nil {
		t.Fatal(err)
	}

	want := sampleRendered()
	if got.HTML != want.HTML {
		t.Errorf("HTML = %q，預期 %q", got.HTML, want.HTML)
	}
	if !slices.Equal(got.TOC, want.TOC) {
		t.Errorf("TOC = %+v，預期 %+v", got.TOC, want.TOC)
	}
	if got.ReadingMin != 3 || !got.HasCode {
		t.Errorf("ReadingMin/HasCode = %d/%v，預期 3/true", got.ReadingMin, got.HasCode)
	}
	if got.Markdown != "## 問題從哪來" {
		t.Errorf("Markdown = %q", got.Markdown)
	}

	// 實際存進去的欄位名要是 html / toc / readingMin / hasCode，
	// Path 拼錯不會報錯，只會多出新欄位，所以比對 key 的集合。
	if keysAfter := sortedKeys(rawDoc(t, c, p.ID)); !slices.Equal(keysBefore, keysAfter) {
		t.Errorf("欄位集合變了（Path 拼錯？）\n之前 %v\n之後 %v", keysBefore, keysAfter)
	}
}

// 沒送 Rendered 的更新（例如只改標題）不能動到已經存好的渲染結果。
func TestUpdateWithoutRenderedKeepsRendered(t *testing.T) {
	s, _ := newTestStore(t)
	r := sampleRendered()
	p := mustCreate(t, s, Post{
		Title: "x", Markdown: "M",
		HTML: r.HTML, TOC: r.TOC, ReadingMin: r.ReadingMin, HasCode: r.HasCode,
	})

	got, err := s.Update(ctx, p.ID, PostPatch{Title: ptr("新標題")})
	if err != nil {
		t.Fatal(err)
	}
	if got.HTML != r.HTML || !slices.Equal(got.TOC, r.TOC) || got.ReadingMin != 3 || !got.HasCode {
		t.Errorf("只改標題卻動到了渲染結果：%+v", got)
	}
}

// 清空內文：Rendered 是空結果，舊的 html、toc、hasCode 都要被蓋掉。
func TestUpdateRenderedEmptyClearsOldValues(t *testing.T) {
	s, c := newTestStore(t)
	r := sampleRendered()
	p := mustCreate(t, s, Post{
		Title: "x", Markdown: "M",
		HTML: r.HTML, TOC: r.TOC, ReadingMin: r.ReadingMin, HasCode: r.HasCode,
	})

	got, err := s.Update(ctx, p.ID, PostPatch{
		Markdown: ptr(""),
		Rendered: &Rendered{ReadingMin: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.HTML != "" || len(got.TOC) != 0 || got.HasCode || got.ReadingMin != 1 {
		t.Errorf("舊的渲染結果沒被清掉：%+v", got)
	}

	// 順便記錄空 TOC 實際存成什麼：只接受「沒有這個值」或「空陣列」，
	// 兩者讀回來都是長度 0，公開頁都能正常處理。
	switch v := rawDoc(t, c, p.ID)["toc"].(type) {
	case nil:
	case []any:
		if len(v) != 0 {
			t.Errorf("toc 應為空，實際 %v", v)
		}
	default:
		t.Errorf("toc 型別 = %T", v)
	}
}
