package view

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

// js/search.js 靠這些 JSON 欄位名運作。欄位名是前後端的契約，改了要同步改 search.js。
func TestSearchIndexItemJSONKeys(t *testing.T) {
	b, err := json.Marshal(SearchIndexItem{Tags: []SearchIndexTag{{Slug: "go", Name: "Go"}}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	want := []string{"date", "kind", "readingMin", "slug", "summary", "tags", "text", "title"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("JSON 欄位 = %v\n預期 %v", got, want)
	}

	tag := m["tags"].([]any)[0].(map[string]any)
	if tag["slug"] != "go" || tag["name"] != "Go" || len(tag) != 2 {
		t.Errorf("tags 的一筆 = %v，預期只有 slug 與 name", tag)
	}
}

// 沒有標籤時要序列化成 []（前端直接 .map，null 會炸），所以後端要給非 nil 的 slice。
// 這個測試記錄「nil slice 會變成 null」這個 Go 的行為，提醒後端別忘了 make。
func TestSearchIndexNilTagsBecomeNull(t *testing.T) {
	b, _ := json.Marshal(SearchIndexItem{})
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m["tags"] != nil {
		t.Fatalf("nil Tags 序列化成 %v，這個測試的前提（變成 null）不成立了", m["tags"])
	}
	b, _ = json.Marshal(SearchIndexItem{Tags: []SearchIndexTag{}})
	_ = json.Unmarshal(b, &m)
	if arr, ok := m["tags"].([]any); !ok || len(arr) != 0 {
		t.Errorf("空 slice 序列化成 %v，預期 []", m["tags"])
	}
}
