package markdown

import "testing"

// 只測 idGenerator.Generate，不依賴 Render。
// 讓你在 Render 還沒寫好之前，就能先把 Generate 寫到綠燈。
//
// 注意：markdown_test.go 引用了 Render 和 Result，編譯同一個 package 時會一起檢查，
// 所以要先放一個空殼讓它編得過（Render 寫好後刪掉空殼即可）：
//
//	type Result struct { ... }
//	func Render(src string) (Result, error) { return Result{}, nil }
//
// 跑法：go test ./internal/markdown/ -run TestIDGenerator -v
func TestIDGenerator(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"問題從哪來", "問題從哪來"},
		{"Cold Start", "cold-start"},
		{"為什麼 cold start 很慢", "為什麼-cold-start-很慢"},
		{"結論：別急！", "結論別急"},
		{"Go 1.22 的新功能", "go-122-的新功能"},
		{"！！！", "section"}, // 備案名；Render 層的測試只要求非空且不重複，這裡你可以改成自己的名字
	}
	for _, c := range cases {
		g := &idGenerator{used: map[string]bool{}}
		if got := string(g.Generate([]byte(c.in), 0)); got != c.want {
			t.Errorf("Generate(%q) = %q，想要 %q", c.in, got, c.want)
		}
	}
}

func TestIDGeneratorDuplicates(t *testing.T) {
	g := &idGenerator{used: map[string]bool{}}
	for _, want := range []string{"重複", "重複-1", "重複-2"} {
		if got := string(g.Generate([]byte("重複"), 0)); got != want {
			t.Errorf("Generate = %q，想要 %q", got, want)
		}
	}
}
