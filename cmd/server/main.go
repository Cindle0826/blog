package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"cindle.dev/blog/internal/auth"
	"cindle.dev/blog/internal/cdn"
	"cindle.dev/blog/internal/config"
	h "cindle.dev/blog/internal/handler"
	"cindle.dev/blog/internal/store"
	"cindle.dev/blog/internal/view"
	"cindle.dev/blog/web"
	"cloud.google.com/go/storage"
	"firebase.google.com/go/v4"

	"cloud.google.com/go/firestore"
	fa "firebase.google.com/go/v4/auth"
)

func main() {
	// init slog
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	// init config
	cfg, err := config.Load()
	if err != nil {
		slog.Error("配置啟動失敗", "[main] errMsg", err.Error())
		os.Exit(1)
	}

	ctx := context.Background()

	// init firebase
	fbClient, err := initFirebase(ctx, cfg)
	if err != nil {
		slog.Error("初始化 Firebase 失敗", "[main] errMsg", err.Error())
		os.Exit(1)
	}

	// init firestore
	fsClient, err := initFireStore(ctx, cfg)
	if err != nil {
		slog.Error("初始化 Firestore 失敗", "[main] errMsg", err.Error())
		os.Exit(1)
	}
	defer func() {
		_ = fsClient.Close()
	}()

	// init GCS client
	gcsClient, err := initGCSClient(ctx)
	if err != nil {
		slog.Error("初始化 GCS Client 失敗", "[main] errMsg", err.Error())
		os.Exit(1)
	}
	defer func() {
		_ = gcsClient.Close()
	}()

	// init repository
	postsRepo := store.NewPostStore(fsClient)
	tagRepo := store.NewTagStore(fsClient)
	imageRepo := store.NewImageStore(gcsClient, cfg.GCS.ImageBucketName)
	renderRepo, err := view.NewRenderer(cfg.Site)
	if err != nil {
		slog.Error("初始化 render 失敗", "[main] errMsg", err.Error())
		os.Exit(1)
	}

	// init purge
	purger := cdn.NewPurger(&http.Client{Timeout: 5 * time.Second}, cfg.Server.PurgeOrigins)

	// init handler
	postsHandler := h.NewPostHandler(postsRepo, tagRepo)
	tagHandler := h.NewTagHandler(tagRepo, postsRepo)
	uploadHandler := h.NewUploadHandler(imageRepo)
	imageHandler := h.NewImageHandler(imageRepo)

	// page handler
	publicHandler := h.NewPublicHandler(postsRepo, tagRepo, renderRepo, cfg.Site)

	// cache handler
	cacheHandler := h.NewCacheHandler(purger)

	// init api handler
	api := http.NewServeMux()

	// posts
	api.HandleFunc("POST /posts", postsHandler.Create)
	api.HandleFunc("GET /posts/{id}", postsHandler.Get)
	api.HandleFunc("GET /posts", postsHandler.List)
	api.HandleFunc("DELETE /posts/{id}", postsHandler.Delete)
	api.HandleFunc("POST /posts/{id}/publish", postsHandler.SetPublished)
	api.HandleFunc("PATCH /posts/{id}", postsHandler.Update)

	// tags
	api.HandleFunc("GET /tags", tagHandler.List)
	api.HandleFunc("POST /tags", tagHandler.Create)
	api.HandleFunc("PUT /tags/{slug}", tagHandler.Update)

	// uploads
	api.HandleFunc("POST /uploads", uploadHandler.Create)

	// cache
	api.HandleFunc("POST /cache/purge", cacheHandler.Purge)

	root := http.NewServeMux()

	// init Auth middleware
	authenticator := auth.NewAuthenticator(fbClient, cfg.Firebase.AdminUIDs)
	root.Handle("/api/", http.StripPrefix("/api", authenticator.RequireAdmin(api)))

	// images
	root.HandleFunc("GET /images/{path...}", imageHandler.Get)

	// pages
	public := http.NewServeMux()
	publicHandler.Register(public)

	root.Handle("GET /static/", h.StaticHandler(web.Static))
	root.Handle("/", public)

	// middleware
	var handler http.Handler = root
	handler = h.Gzip(handler)
	handler = h.SecurityHeaders(!cfg.Dev)(handler)
	handler = h.Recover(handler)
	handler = h.Logger(cfg.Server.TrustedProxies)(handler)

	addr := ":" + cfg.Server.Port
	slog.Info("Server Running ...", "addr", addr)
	if err := http.ListenAndServe(addr, handler); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("server failed to start", "err", err)
		os.Exit(1)
	}
}

func initFirebase(ctx context.Context, cfg config.Config) (*fa.Client, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: cfg.Firebase.ProjectID})
	if err != nil {
		return nil, fmt.Errorf("firebase app: %w", err)
	}

	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("firebase auth client: %w", err)
	}
	return client, nil
}

func initFireStore(ctx context.Context, cfg config.Config) (*firestore.Client, error) {
	client, err := firestore.NewClient(ctx, cfg.Firestore.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("firestore client: %w", err)
	}

	return client, nil
}

func initGCSClient(ctx context.Context) (*storage.Client, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("GCS Client: %w", err)
	}

	return client, nil
}
