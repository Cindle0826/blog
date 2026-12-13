package auth

// RequireAdmin 的測試。
//
// 這是整個後台唯一的大門：main.go 把整個 /api/ 包在它底下，所以 POST /api/uploads、
// 發文、改文、刪文都靠它擋人。它擋錯一次，就是「全世界有 Google 帳號的人都能上傳／發文」。
//
// 這裡用假的 tokenVerifier，不連 Firebase。刻意測的是「誰能過、誰不能過、不能過的時候
// 後面的 handler 有沒有被呼叫到」——最後一項最重要：回了 401 卻還是執行了 handler，
// 一樣是漏洞。
//
// 沒測到的：token 過期、token 無效、抓不到 Google 公鑰這三種 Firebase 錯誤的分流。
// 它們靠 firebase 套件內部的錯誤型別判斷，測試端建不出來，改由 http_tests 用真的過期 token 驗。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	fbauth "firebase.google.com/go/v4/auth"
)

type fakeVerifier struct {
	token *fbauth.Token
	err   error
	calls int
	got   string
}

func (f *fakeVerifier) VerifyIDToken(_ context.Context, token string) (*fbauth.Token, error) {
	f.calls++
	f.got = token
	return f.token, f.err
}

func tokenFor(uid string) *fbauth.Token {
	return &fbauth.Token{UID: uid}
}

// run 用給定的 verifier 與白名單打一個請求，回傳狀態碼、後面的 handler 有沒有被呼叫、
// 以及 handler 裡讀到的 UID。
func run(t *testing.T, v *fakeVerifier, admins map[string]bool, authz []string) (status int, reached bool, uid string) {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		uid, _ = UIDFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	})
	h := NewAuthenticator(v, admins).RequireAdmin(next)

	req := httptest.NewRequest("POST", "/uploads", nil)
	for _, a := range authz {
		req.Header.Add("Authorization", a)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, reached, uid
}

var admins = map[string]bool{"admin-uid": true}

func TestRequireAdminAllowsWhitelistedUID(t *testing.T) {
	v := &fakeVerifier{token: tokenFor("admin-uid")}
	status, reached, uid := run(t, v, admins, []string{"Bearer good-token"})

	if status != http.StatusOK || !reached {
		t.Fatalf("白名單 UID 應該通過：status=%d reached=%v", status, reached)
	}
	if uid != "admin-uid" {
		t.Errorf("後面的 handler 應該能用 UIDFrom 拿到 UID，得到 %q", uid)
	}
	if v.got != "good-token" {
		t.Errorf("拿去驗證的應該是 Bearer 後面的 token，得到 %q", v.got)
	}
}

// 沒帶 token：401，而且不能去問 Firebase（沒東西可以問），後面的 handler 不能被執行。
func TestRequireAdminRejectsMissingOrMalformedAuthorization(t *testing.T) {
	cases := []struct {
		name  string
		authz []string
	}{
		{"完全沒有 Authorization", nil},
		{"空字串", []string{""}},
		{"只有 Bearer 沒有 token", []string{"Bearer"}},
		{"Bearer 後面只有空白", []string{"Bearer    "}},
		{"不是 Bearer（Basic）", []string{"Basic dXNlcjpwYXNz"}},
		{"沒有空白的 Bearertoken", []string{"Bearertoken123"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := &fakeVerifier{token: tokenFor("admin-uid")} // 就算驗證器會放行，也不該走到
			status, reached, _ := run(t, v, admins, tc.authz)

			if status != http.StatusUnauthorized {
				t.Errorf("預期 401，得到 %d", status)
			}
			if reached {
				t.Error("沒帶有效 token，後面的 handler 卻被執行了")
			}
			if v.calls != 0 {
				t.Errorf("沒有 token 可驗，不該呼叫 Firebase（呼叫了 %d 次）", v.calls)
			}
		})
	}
}

// 「Bearer」這個字大小寫都要認（HTTP 規格寫的是不分大小寫）。
func TestRequireAdminBearerIsCaseInsensitive(t *testing.T) {
	for _, prefix := range []string{"bearer", "BEARER", "Bearer"} {
		v := &fakeVerifier{token: tokenFor("admin-uid")}
		status, reached, _ := run(t, v, admins, []string{prefix + " tok"})
		if status != http.StatusOK || !reached {
			t.Errorf("%q 應該通過：status=%d reached=%v", prefix, status, reached)
		}
	}
}

// 驗證失敗（簽章不對、被竄改……）：401，handler 不能被執行。
func TestRequireAdminRejectsTokenThatFailsVerification(t *testing.T) {
	v := &fakeVerifier{err: errors.New("signature mismatch")}
	status, reached, _ := run(t, v, admins, []string{"Bearer forged"})

	if status != http.StatusUnauthorized {
		t.Errorf("預期 401，得到 %d", status)
	}
	if reached {
		t.Error("token 驗證失敗，handler 卻被執行了")
	}
}

// 整份檔案最重要的一則：token 完全合法（Google 簽的、沒過期），但 UID 不在白名單。
// 全世界有 Google 帳號的人都拿得到這種 token。只做第一道驗證的話，他們都能上傳、發文。
// 要回 403（不是 401：身分沒問題，是沒有權限），handler 不能被執行。
func TestRequireAdminRejectsValidTokenFromNonWhitelistedUID(t *testing.T) {
	v := &fakeVerifier{token: tokenFor("stranger-uid")}
	status, reached, _ := run(t, v, admins, []string{"Bearer valid-but-not-admin"})

	if status != http.StatusForbidden {
		t.Errorf("預期 403，得到 %d", status)
	}
	if reached {
		t.Error("UID 不在白名單，handler 卻被執行了")
	}
}

// 白名單是空的（或 nil）：誰都不能過，包括拿到合法 token 的人。
// 設定端也會在這種情況拒絕啟動，這裡是第二道保險：即使有人繞過了設定檢查，預設也是「沒人」。
func TestRequireAdminEmptyWhitelistAllowsNobody(t *testing.T) {
	for name, a := range map[string]map[string]bool{"空 map": {}, "nil": nil} {
		t.Run(name, func(t *testing.T) {
			v := &fakeVerifier{token: tokenFor("admin-uid")}
			status, reached, _ := run(t, v, a, []string{"Bearer tok"})
			if status != http.StatusForbidden || reached {
				t.Errorf("白名單為空時應該一律 403：status=%d reached=%v", status, reached)
			}
		})
	}
}

// 白名單的值是 false 的 UID 不算在名單內（防止 map 的 key 存在但值為 false 被誤判）。
func TestRequireAdminUIDMarkedFalseIsNotAdmin(t *testing.T) {
	v := &fakeVerifier{token: tokenFor("x")}
	status, reached, _ := run(t, v, map[string]bool{"x": false}, []string{"Bearer tok"})
	if status != http.StatusForbidden || reached {
		t.Errorf("值為 false 不該通過：status=%d reached=%v", status, reached)
	}
}

// 只認 Authorization 標頭；多個標頭時取第一個，不能因為第二個有效就放行。
func TestRequireAdminOnlyFirstAuthorizationHeaderCounts(t *testing.T) {
	v := &fakeVerifier{err: errors.New("bad")}
	status, reached, _ := run(t, v, admins, []string{"Bearer forged", "Bearer other"})
	if status != http.StatusUnauthorized || reached {
		t.Errorf("status=%d reached=%v", status, reached)
	}
	if v.got != "forged" {
		t.Errorf("應該驗第一個標頭的 token，驗了 %q", v.got)
	}
}
