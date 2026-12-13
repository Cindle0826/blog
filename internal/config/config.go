package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"cindle.dev/blog/internal/view"
)

const (
	iconGithub = "github"
	iconEmail  = "email"
)

type Config struct {
	Server    Server
	Firebase  Firebase
	Firestore Firestore
	GCS       GCS
	Dev       bool
	Site      view.Site
}

type Server struct {
	Port           string
	TrustedProxies int
	PurgeOrigins   []string
}

type Firebase struct {
	ProjectID string

	// /api/* 的白名單。用 map 而不是 slice——查詢 O(1)，
	// 而且 `if !admins[uid]` 讀起來就是「不在白名單」。
	AdminUIDs map[string]bool
}

type Firestore struct {
	ProjectID string
}

type GCS struct {
	ImageBucketName string
}

// Load 讀環境變數。設定不完整就回 error，不要退回預設值——
// 白名單沒設是部署疏失，而疏失的安全解讀是「不給存取」。
func Load() (Config, error) {
	cfg := Config{
		Server: Server{
			Port: GetEnvOr("PORT", "8080"),
		},
		Firebase: Firebase{
			// Cloud Run 不會自己注入 GOOGLE_CLOUD_PROJECT，透過 cloud_run.tf 設置。
			// Firebase project ID 跟 GCP project ID 是同一個字串，不要另開變數。
			ProjectID: GetEnvOr("GOOGLE_CLOUD_PROJECT", ""),
		},
		Firestore: Firestore{
			ProjectID: GetEnvOr("GOOGLE_CLOUD_PROJECT", ""),
		},
		GCS: GCS{
			ImageBucketName: GetEnvOr("BLOG_UPLOADS_BUCKET", ""),
		},
		Dev: os.Getenv("BLOG_DEV") == "1",
		Site: view.Site{
			BaseURL:  strings.TrimSpace(GetEnvOr("BLOG_BASE_URL", "")),
			BuildTag: GetEnvOr("BLOG_BUILD_TAG", "dev"),
			Name:     "Cindle",
			Tagline:  "同一個坑，我踩過兩次。",
			Lang:     "zh-Hant",
			Author: view.Author{
				Name:   "Cindle",
				Bio:    "Backend 與 SRE 工程師，現在開發 AIGC 應用程式，自學 Go 與 Rust。把踩過的坑寫下來，免得再踩一次",
				Avatar: "/static/img/avatar.svg",
				Email:  "",
			},
			Nav: []view.NavItem{
				{
					Label: "文章",
					Href:  "/posts",
				},
				{
					Label: "知識庫",
					Href:  "/notes",
				},
				{
					Label: "標籤",
					Href:  "/tags",
				},
				{
					Label: "關於",
					Href:  "/about",
				},
			},
			Social: []view.SocialLink{
				{
					Label: "Github",
					Href:  "https://github.com/Cindle0826",
					Icon:  iconGithub,
				},
				{
					Label: "Email",
					Href:  "mailto:cindle0826@gmail.com",
					Icon:  iconEmail,
				},
			},
		},
	}

	// 處理要代理數目，用於 Logger 抓取真實 IP
	n, err := strconv.Atoi(GetEnvOr("BLOG_TRUSTED_PROXIES", "0"))
	if err != nil {
		return Config{}, errors.New("BLOG_TRUSTED_PROXIES 不為整數，要用它來判斷 http request 有幾層代理")
	}

	if n < 0 {
		return Config{}, fmt.Errorf("BLOG_TRUSTED_PROXIES 設置不能為負數: %d", n)
	}

	cfg.Server.TrustedProxies = n

	// 處理要清除 CDN 的 url
	items := strings.TrimSpace(GetEnvOr("BLOG_PURGE_ORIGINS", ""))
	if len(items) != 0 {
		purgeOrigins, err := createPurgeOrigins(strings.Split(items, ","))
		if err != nil {
			return Config{}, err
		}
		cfg.Server.PurgeOrigins = purgeOrigins
	}

	if cfg.Firebase.ProjectID == "" {
		return Config{}, errors.New("GOOGLE_CLOUD_PROJECT 未設定：Admin SDK 要用它比對 ID token 的 aud 宣告")
	}

	if cfg.GCS.ImageBucketName == "" {
		return Config{}, errors.New("cloud run 未設置圖片上傳 bucket name")
	}

	admins, err := parseAdminUIDs(os.Getenv("ADMIN_UIDS"))
	if err != nil {
		return Config{}, err
	}
	cfg.Firebase.AdminUIDs = admins

	if cfg.Site.BaseURL == "" {
		if cfg.Dev {
			cfg.Site.BaseURL = "http://localhost:" + cfg.Server.Port
		} else {
			return Config{}, errors.New("BLOG_BASE_URL 未設定")
		}
	}
	cfg.Site.BaseURL = strings.TrimRight(cfg.Site.BaseURL, "/")

	// 設置 BaseURL
	err = createBaseURL(cfg.Site.BaseURL, cfg.Dev)
	if err != nil {
		return Config{}, err
	}

	// 設了這個變數，Admin SDK 就完全跳過簽章驗證（auth/token_verifier.go:172）。
	// 本機是功能，線上等於認證機制不存在，所以在這裡擋掉。
	if os.Getenv("FIREBASE_AUTH_EMULATOR_HOST") != "" && !cfg.Dev {
		return Config{}, errors.New("偵測到 FIREBASE_AUTH_EMULATOR_HOST 但 BLOG_DEV != 1，拒絕啟動")
	}

	return cfg, nil
}

func parseAdminUIDs(raw string) (map[string]bool, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("ADMIN_UIDS 未設定，拒絕啟動")
	}

	admins := make(map[string]bool)
	for s := range strings.SplitSeq(raw, ",") {
		if s = strings.TrimSpace(s); s != "" {
			admins[s] = true
		}
	}
	// 防 ADMIN_UIDS=,,, ——raw 不是空字串，但拆完一個有效 UID 都沒有。
	if len(admins) == 0 {
		return nil, errors.New("ADMIN_UIDS 只有逗號沒有內容")
	}
	return admins, nil
}

func createPurgeOrigins(paths []string) ([]string, error) {

	var purgeOrigins []string
	names := map[string]bool{}
	for _, item := range paths {

		item := strings.TrimSpace(item)
		item = strings.TrimRight(item, "/")

		if len(item) == 0 {
			continue
		}

		if _, exists := names[item]; exists {
			continue
		}

		u, err := url.Parse(item)
		if err != nil {
			return nil, fmt.Errorf("BLOG_PURGE_ORIGINS 轉換 url 有誤: %w", err)
		}

		if u.Scheme != "http" && u.Scheme != "https" {
			return nil, fmt.Errorf("BLOG_PURGE_ORIGINS 開頭不為 http 或是 https")
		}

		if len(u.Host) == 0 {
			return nil, fmt.Errorf("BLOG_PURGE_ORIGINS host 為空")
		}

		if len(u.Path) != 0 {
			return nil, fmt.Errorf("BLOG_PURGE_ORIGINS path 不為空")
		}

		if len(u.RawQuery) != 0 {
			return nil, fmt.Errorf("BLOG_PURGE_ORIGINS rawQuery 不為空")
		}

		if u.User != nil {
			return nil, fmt.Errorf("BLOG_PURGE_ORIGINS user 不為空")
		}

		names[item] = true
		purgeOrigins = append(purgeOrigins, item)
	}
	return purgeOrigins, nil
}

func createBaseURL(path string, dev bool) error {
	u, err := url.Parse(path)

	if err != nil {
		return err
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("BLOG_BASE_URL url 必須為 http 或 https")
	}

	if u.Host == "" {
		return errors.New("BLOG_BASE_URL host 不可為空")
	}

	if u.Scheme == "http" && !dev {
		return errors.New("BLOG_BASE_URL 線上模式下 domain 不可為 http")
	}

	if u.Path != "" {
		return errors.New("BLOG_BASE_URL path 不可攜帶路徑")
	}

	if u.RawQuery != "" {
		return errors.New("BLOG_BASE_URL query 不可攜帶參數")
	}

	if u.Fragment != "" {
		return errors.New("BLOG_BASE_URL fragment 必須為空")
	}
	return nil
}

func GetEnvOr(key, def string) string {
	if v := os.Getenv(key); len(strings.TrimSpace(v)) != 0 {
		return v
	}
	return def
}
