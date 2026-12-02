package link

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	svc := NewService(NewMemoryStore())
	h := NewHandler(svc)
	r := gin.New()
	h.Register(r, "")
	return r
}

func postJSON(r http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestShortenAndRedirect(t *testing.T) {
	r := newTestRouter()

	rec := postJSON(r, "/shorten", `{"url":"https://douyin.com/follow"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("shorten: want 200, got %d, body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Code == "" {
		t.Fatal("empty code")
	}

	req := httptest.NewRequest(http.MethodGet, "/"+resp.Code, nil)
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)

	if rr.Code != http.StatusFound {
		t.Fatalf("redirect: want 302, got %d", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "https://douyin.com/follow" {
		t.Fatalf("bad location: %s", loc)
	}
}

// 同一个长链接重复提交，必须返回同一个短码。
func TestCreateIdempotent(t *testing.T) {
	r := newTestRouter()

	codes := make([]string, 0, 2)
	for i := 0; i < 2; i++ {
		rec := postJSON(r, "/shorten", `{"url":"https://example.com/same"}`)
		var resp struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		codes = append(codes, resp.Code)
	}
	if codes[0] != codes[1] {
		t.Fatalf("want same code, got %s and %s", codes[0], codes[1])
	}
}

// 并发创建不同链接，必须得到互不相同的短码。
func TestConcurrentUniqueCodes(t *testing.T) {
	r := newTestRouter()
	const n = 100

	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		codes = make(map[string]struct{}, n)
	)

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := `{"url":"https://example.com/` + itoa(i) + `"}`
			rec := postJSON(r, "/shorten", body)
			if rec.Code != http.StatusOK {
				return
			}
			var resp struct {
				Code string `json:"code"`
			}
			if json.Unmarshal(rec.Body.Bytes(), &resp) != nil {
				return
			}
			mu.Lock()
			codes[resp.Code] = struct{}{}
			mu.Unlock()
		}(i)
	}
	wg.Wait()

	if len(codes) != n {
		t.Fatalf("want %d unique codes, got %d", n, len(codes))
	}
}

func TestInvalidURL(t *testing.T) {
	r := newTestRouter()
	for _, body := range []string{
		`{"url":""}`,
		`{"url":"not-a-url"}`,
		`{"url":"ftp://example.com/x"}`,
	} {
		rec := postJSON(r, "/shorten", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body=%s: want 400, got %d", body, rec.Code)
		}
	}
}

func TestListOrder(t *testing.T) {
	r := newTestRouter()
	for _, u := range []string{"https://example.com/1", "https://example.com/2"} {
		postJSON(r, "/shorten", `{"url":"`+u+`"}`)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/links", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	var items []Link
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("want 2 items, got %d", len(items))
	}
	// 倒序：最新的在前
	if items[0].URL != "https://example.com/2" {
		t.Fatalf("want newest first, got %s", items[0].URL)
	}
}

func itoa(i int) string {
	const digits = "0123456789"
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{digits[i%10]}, b...)
		i /= 10
	}
	return string(b)
}
