package auth

// 用「真的」Firebase Admin SDK 客戶端測 RequireAdmin。
//
// middleware_test.go 用假的 tokenVerifier，測的是「驗證結果出來以後，誰能過」；
// 這個檔案補的是它測不到的那一半：SDK 自己判斷 token 的內容、過期與錯誤型別，
// 以及 middleware 把這些錯誤型別翻成 401 與哪一句訊息。這一段靠 firebase 套件內部的
// 錯誤型別判斷，假的 verifier 建不出來，升級 firebase.google.com/go/v4 時最容易悄悄變掉。
//
// 做法：SDK 官方有模擬器模式（環境變數 FIREBASE_AUTH_EMULATOR_HOST）。這個模式下，
// 內容與時間照常檢查（專案 ID、簽發者、sub、過期、未來簽發），只有兩件事不一樣：
//  1. 不檢查簽章，所以 token 可以自己造，不需要 Google 的私鑰。
//  2. 驗完會多打一個「查使用者」的請求到那個位址；這裡用本機的 httptest 假伺服器回答。
//
// 因此，這些測試證明不了的事（要靠 http_tests 用真的 token 驗）：
//   - 簽章是否真的被檢查、Google 公鑰抓不抓得到
//   - 伺服器的服務帳號有沒有 firebaseauth.viewer 之類的權限
//   - 被停用、被撤銷的使用者：模擬器模式一律會查，正式環境的 VerifyIDToken 不查，
//     兩邊行為不同，所以刻意不測，免得給出錯誤的安心感。
//
// 安全：環境變數只用 t.Setenv 設在這個測試裡，指向 127.0.0.1 的假伺服器；
// 測試結束就還原，不會碰到 Google，也不會影響其他測試。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	firebase "firebase.google.com/go/v4"
	fbauth "firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
)

const sdkProject = "demo-cindle-blog-test"

// newSDKClient 用跟 main.go 一樣的方式（firebase.NewApp + app.Auth）建出真的客戶端。
// emulatorHost 為空字串就是正式模式；不為空就是模擬器模式，並指向那個位址。
//
// WithoutAuthentication 只是讓測試不需要本機有 Google 憑證（CI 沒有）；
// 它不影響 token 的檢查邏輯。
func newSDKClient(t *testing.T, emulatorHost string) *fbauth.Client {
	t.Helper()
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", emulatorHost)

	app, err := firebase.NewApp(context.Background(),
		&firebase.Config{ProjectID: sdkProject}, option.WithoutAuthentication())
	if err != nil {
		t.Fatalf("firebase.NewApp：%v", err)
	}
	c, err := app.Auth(context.Background())
	if err != nil {
		t.Fatalf("app.Auth：%v", err)
	}
	return c
}

// fakeLookupServer 回答 SDK 在模擬器模式下的「查使用者」請求：誰來問，就回一個存在、
// 沒被停用的使用者。路徑與格式來自 SDK 原始碼（user_mgt.go 的 /accounts:lookup）。
func fakeLookupServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/accounts:lookup") {
			http.NotFound(w, r)
			return
		}
		var req struct {
			LocalID []string `json:"localId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		users := make([]map[string]any, 0, len(req.LocalID))
		for _, id := range req.LocalID {
			users = append(users, map[string]any{"localId": id})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"users": users})
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

// unsignedToken 造一個沒有簽章的 JWT（alg: none，跟 Firebase 模擬器發的一樣）。
// claims 先放一組合法的預設值，再用 override 覆蓋；值給 nil 就是把那個欄位拿掉。
func unsignedToken(override map[string]any) string {
	now := time.Now().Unix()
	claims := map[string]any{
		"iss": "https://securetoken.google.com/" + sdkProject,
		"aud": sdkProject,
		"sub": "admin-uid",
		"iat": now - 60,
		"exp": now + 3600,
	}
	for k, v := range override {
		if v == nil {
			delete(claims, k)
			continue
		}
		claims[k] = v
	}
	enc := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	return enc(map[string]string{"alg": "none", "typ": "JWT"}) + "." + enc(claims) + "."
}

// sdkRun 用真的客戶端打一個請求，回傳狀態碼、錯誤訊息文字、後面的 handler 有沒有被呼叫。
func sdkRun(t *testing.T, client *fbauth.Client, token string) (status int, body string, reached bool) {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})
	h := NewAuthenticator(client, map[string]bool{"admin-uid": true}).RequireAdmin(next)

	req := httptest.NewRequest("POST", "/uploads", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String(), reached
}

func TestSDKAcceptsValidTokenFromAllowlistedAdmin(t *testing.T) {
	c := newSDKClient(t, fakeLookupServer(t))

	status, body, reached := sdkRun(t, c, unsignedToken(nil))
	if status != http.StatusOK || !reached {
		t.Fatalf("合法的管理員 token 應該通過：status=%d reached=%v body=%s", status, reached, body)
	}
}

func TestSDKRejectsValidTokenFromNonAdmin(t *testing.T) {
	c := newSDKClient(t, fakeLookupServer(t))

	status, _, reached := sdkRun(t, c, unsignedToken(map[string]any{"sub": "someone-else"}))
	if status != http.StatusForbidden || reached {
		t.Fatalf("token 合法但不在白名單，應該 403 且不呼叫 handler：status=%d reached=%v", status, reached)
	}
}

// 過期要回「登入已過期」，不是「登入憑證無效」：前端靠這句話決定要不要叫使用者重新登入。
// 這是 middleware 靠 fbauth.IsIDTokenExpired 判斷的那一支，SDK 升級後最怕它變掉。
func TestSDKExpiredTokenGetsExpiredMessage(t *testing.T) {
	c := newSDKClient(t, fakeLookupServer(t))
	now := time.Now().Unix()

	status, body, reached := sdkRun(t, c, unsignedToken(map[string]any{
		"iat": now - 7200,
		"exp": now - 3600, // 一小時前就過期，遠超過 SDK 容許的時鐘誤差
	}))
	if status != http.StatusUnauthorized || reached {
		t.Fatalf("過期 token 應該 401 且不呼叫 handler：status=%d reached=%v", status, reached)
	}
	if !strings.Contains(body, "登入已過期") {
		t.Fatalf("過期應該回「登入已過期」，實際：%s", body)
	}
}

// 這些都是「token 本身有問題」，一律 401 + 「登入憑證無效」，而且不能呼叫到後面的 handler。
// 其中最重要的是 aud/iss：別人的 Firebase 專案發的 token，絕對不能拿來登入我們的後台。
func TestSDKRejectsMalformedOrForeignTokens(t *testing.T) {
	c := newSDKClient(t, fakeLookupServer(t))

	cases := []struct {
		name  string
		token string
	}{
		{"別的 Firebase 專案發的（aud 不同）", unsignedToken(map[string]any{"aud": "someone-elses-project"})},
		{"別的簽發者（iss 不同）", unsignedToken(map[string]any{"iss": "https://securetoken.google.com/someone-elses-project"})},
		{"沒有 sub", unsignedToken(map[string]any{"sub": nil})},
		{"sub 是空字串", unsignedToken(map[string]any{"sub": ""})},
		{"sub 超過 128 字元", unsignedToken(map[string]any{"sub": strings.Repeat("a", 129)})},
		{"簽發時間在未來", unsignedToken(map[string]any{"iat": time.Now().Unix() + 7200, "exp": time.Now().Unix() + 10800})},
		{"只有兩段", "aaa.bbb"},
		{"根本不是 JWT", "not-a-jwt"},
		{"JWT 格式但內容不是 JSON", "e30.bm90LWpzb24."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body, reached := sdkRun(t, c, tc.token)
			if status != http.StatusUnauthorized || reached {
				t.Fatalf("應該 401 且不呼叫 handler：status=%d reached=%v body=%s", status, reached, body)
			}
			if !strings.Contains(body, "登入憑證無效") {
				t.Fatalf("應該回「登入憑證無效」，實際：%s", body)
			}
		})
	}
}

// 防偽造：正式模式（沒設模擬器位址）的客戶端，必須拒絕沒有簽章的 token。
// 這是整個後台的底線——如果它放行，任何人都能自己造一張 token 假冒管理員。
// 這個檢查在簽章驗證之前就失敗（缺 kid、算法不是 RS256），所以不需要網路。
func TestSDKProductionModeRejectsUnsignedToken(t *testing.T) {
	c := newSDKClient(t, "")

	status, body, reached := sdkRun(t, c, unsignedToken(nil))
	if status != http.StatusUnauthorized || reached {
		t.Fatalf("正式模式不能接受沒簽章的 token！status=%d reached=%v body=%s", status, reached, body)
	}
}
