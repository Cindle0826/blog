package handler

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// captureLog 在測試期間把 slog 輸出導到 buffer，結束後還原成 TestMain 設的 io.Discard。
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestRecoverPassesThroughWithoutPanic(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("ok"))
	})
	rec := httptest.NewRecorder()
	Recover(next).ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))

	if rec.Code != http.StatusTeapot || rec.Body.String() != "ok" {
		t.Errorf("沒有 panic 時要原封不動：得到 %d %q", rec.Code, rec.Body.String())
	}
}

func TestRecoverTurnsPanicInto500(t *testing.T) {
	logs := captureLog(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p *string
		_ = *p // nil pointer dereference，跟 PATCH 開發時遇到的一樣
	})
	rec := httptest.NewRecorder()
	Recover(next).ServeHTTP(rec, httptest.NewRequest("PATCH", "/posts/abc", nil))

	msg := assertError(t, rec, http.StatusInternalServerError, "internal")
	if strings.Contains(msg, "nil pointer") {
		t.Errorf("回給前端的訊息不能帶 panic 內容：%q", msg)
	}

	out := logs.String()
	for _, want := range []string{"handler panic", "PATCH", "/posts/abc", "nil pointer", "stack="} {
		if !strings.Contains(out, want) {
			t.Errorf("log 少了 %q：\n%s", want, out)
		}
	}
	// stack 要指得到出事的那一行，不然 log 只知道「nil pointer」
	if !strings.Contains(out, "middleware_test.go") {
		t.Errorf("stack 裡應該有出事的檔案：\n%s", out)
	}
}

func TestRecoverPanicWithError(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("something broke")
	})
	rec := httptest.NewRecorder()
	Recover(next).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	assertError(t, rec, http.StatusInternalServerError, "internal")
}

// http.ErrAbortHandler 是 net/http 約定的「故意中止」，要原樣交還，不能吞掉變成 500。
func TestRecoverRepanicsErrAbortHandler(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	})

	defer func() {
		if v := recover(); v != http.ErrAbortHandler {
			t.Errorf("recover() = %v，預期重新 panic http.ErrAbortHandler", v)
		}
	}()
	Recover(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	t.Error("沒有重新 panic")
}

func TestLoggerCallsNextAndLogs(t *testing.T) {
	logs := captureLog(t)
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusCreated)
	})
	rec := httptest.NewRecorder()
	Logger(0)(next).ServeHTTP(rec, httptest.NewRequest("POST", "/api/posts", nil))

	if !called || rec.Code != http.StatusCreated {
		t.Errorf("Logger 要呼叫 next 並保留它的回應：called=%v code=%d", called, rec.Code)
	}
	out := logs.String()
	for _, want := range []string{"method=POST", "url=/api/posts"} {
		if !strings.Contains(out, want) {
			t.Errorf("log 少了 %q：\n%s", want, out)
		}
	}
}

// main.go 的順序是 Logger(proxies)(Recover(root))：panic 被接住後，Logger 還記得到這筆請求。
func TestLoggerStillLogsWhenRecoverCatchesPanic(t *testing.T) {
	logs := captureLog(t)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})
	rec := httptest.NewRecorder()
	Logger(0)(Recover(next)).ServeHTTP(rec, httptest.NewRequest("GET", "/api/posts/x", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("狀態碼 = %d，預期 500", rec.Code)
	}
	if !strings.Contains(logs.String(), "API Handle time") {
		t.Errorf("Logger 沒有記到發生 panic 的請求：\n%s", logs.String())
	}
}

// Logger 記的 ip 要經過 ClientIP：有代理時取 X-Forwarded-For 右邊數來第 proxies 個，
// 沒有代理時不信標頭。細節的規格在 middleware_clientip_test.go，這裡只確認 Logger 真的有接上。
func TestLoggerIPUsesClientIP(t *testing.T) {
	tests := []struct {
		name    string
		proxies int
		want    string
		notWant string
	}{
		{"兩層代理：取右邊數來第二個", 2, "ip=203.0.113.5", "ip=6.6.6.6"},
		{"沒有代理：不信偽造的標頭，用 RemoteAddr", 0, "ip=34.0.0.1", "ip=203.0.113.5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLog(t)
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = "34.0.0.1:5555"
			req.Header.Set("X-Forwarded-For", "6.6.6.6, 203.0.113.5, 151.101.0.1")
			Logger(tt.proxies)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(httptest.NewRecorder(), req)

			out := logs.String()
			if !strings.Contains(out, tt.want) {
				t.Errorf("log 少了 %q：\n%s", tt.want, out)
			}
			if strings.Contains(out, tt.notWant) {
				t.Errorf("log 不該出現 %q：\n%s", tt.notWant, out)
			}
		})
	}
}
