package handler

import (
	"context"
	"errors"
	"net/http"

	"cindle.dev/blog/internal/cdn"
	"cindle.dev/blog/internal/httpx"
)

const PurgeLimitMax = 20

type purger interface {
	Purge(ctx context.Context, paths []string) error
}

type CacheHandler struct {
	p purger
}

type PurgePostRequest struct {
	Paths []string `json:"paths"`
}

func NewCacheHandler(p purger) *CacheHandler {
	return &CacheHandler{p}
}

func (c *CacheHandler) Purge(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, _1MB)

	var req PurgePostRequest
	err := handleDecodeBody(r.Body, &req)
	if err != nil {
		handleError(err, w)
		return
	}

	if len(req.Paths) == 0 || len(req.Paths) > PurgeLimitMax {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_request", "path 傳入為空")
		return
	}

	err = c.p.Purge(r.Context(), req.Paths)
	if err != nil {
		if errors.Is(err, cdn.ErrInvalidPath) {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		httpx.WriteError(w, http.StatusBadGateway, "purge_failed", "頁面快取清除失敗")
		httpx.WriteErrLog("伺服器回應失敗", "Purger", "[cache_handler] errMsg", err)
		return
	}

	// 5. 去重（保持順序）
	// 6. c.p.Purge(r.Context(), paths)
	//    失敗 → 寫 log，回 502 purge_failed，訊息固定一句話
	// 7. 成功 → w.WriteHeader(http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)

}
