package cdn

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
)

var ErrInvalidPath = errors.New("invalid path")

type Purger struct {
	Client  *http.Client
	origins []string
}

func NewPurger(client *http.Client, origins []string) *Purger {
	return &Purger{Client: client, origins: origins}
}

func (p *Purger) Purge(ctx context.Context, paths []string) error {
	for _, path := range paths {
		if !ValidPath(path) {
			return fmt.Errorf("path: %s 不合法: %w", path, ErrInvalidPath)
		}
	}

	var origins []string
	for _, o := range p.origins {
		origins = append(origins, strings.TrimRight(o, "/"))
	}

	// 對每個 origin 來源做 Purge
	var errs []error
	names := map[string]bool{}
	for _, origin := range origins {
		for _, path := range paths {

			// 判斷是否請求過
			if _, exists := names[origin+path]; exists {
				continue
			}

			req, err := http.NewRequestWithContext(ctx, "PURGE", origin+path, nil)
			if err != nil {
				errs = append(errs, fmt.Errorf("request fail, url: %s, err: %w", origin+path, err))
				continue
			}

			resp, err := p.Client.Do(req)
			if err != nil {
				errs = append(errs, fmt.Errorf("response fail, url: %s, err: %w", origin+path, err))
				continue
			}

			_ = resp.Body.Close()

			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				errs = append(errs, fmt.Errorf("response fail, url: %s, code: %w", origin+path, err))
			}

			names[origin+path] = true
		}
	}

	return errors.Join(errs...)
}

func ValidPath(path string) bool {
	if !strings.HasPrefix(path, "/") {
		return false
	}

	if strings.HasPrefix(path, "//") {
		return false
	}

	if strings.ContainsAny(path, "?#\\") {
		return false
	}

	for _, r := range path {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}

	return true
}
