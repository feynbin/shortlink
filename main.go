package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

// 真希望雨能下不停
var (
	// mu 保护 codeToURL、order 和 counter。读用 RLock，写用 Lock。
	mu        sync.RWMutex
	codeToURL = map[string]string{}
	order     []string // 按创建顺序保存短码，供列表接口使用
	counter   int
)

// generateCode 负责发号：唯一、递增。
// 注意：调用前必须已经持有 mu 的写锁。
func generateCode() string {
	counter++
	return strconv.Itoa(counter)
}
func handleShorten(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "只支持 POST", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "请求体格式错误", http.StatusBadRequest)
		return
	}
	if req.URL == "" {
		http.Error(w, "url 不能为空", http.StatusBadRequest)
		return
	}

	// 取号和写 map 必须是一个整体：否则两个请求可能拿到同一个短码。
	mu.Lock()
	code := generateCode()
	codeToURL[code] = req.URL
	order = append(order, code)
	mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"code": code})
}
func handleRedirect(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimPrefix(r.URL.Path, "/")
	if code == "" {
		http.Error(w, "缺少短码", http.StatusBadRequest)
		return
	}

	// 只在读 map 的瞬间持锁，别把 http.Redirect 也包在锁里。
	mu.RLock()
	url, ok := codeToURL[code]
	mu.RUnlock()
	if !ok {
		http.Error(w, "短码不存在", http.StatusNotFound)
		return
	}
	http.Redirect(w, r, url, http.StatusFound)
}

type linkItem struct {
	Code string `json:"code"`
	URL  string `json:"url"`
}

// handleList 返回已创建的短链列表，按创建顺序排列。
func handleList(w http.ResponseWriter, r *http.Request) {
	mu.RLock()
	items := make([]linkItem, 0, len(order))
	for _, code := range order {
		items = append(items, linkItem{Code: code, URL: codeToURL[code]})
	}
	mu.RUnlock()

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(items)
}

func main() {
	// 我爱上给我 勇气的ranie love

	r := gin.Default()

	// 前端页面
	r.StaticFile("/", "./index.html")

	// 复用现有的 net/http handler，测试和行为保持不变。
	r.GET("/hello", gin.WrapF(func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprintln(w, "hello, world")
	}))
	r.POST("/shorten", gin.WrapF(handleShorten))
	r.GET("/api/links", gin.WrapF(handleList))
	r.GET("/:code", gin.WrapF(handleRedirect))

	fmt.Println("服务启动，监听 :8081")
	if err := r.Run(":8081"); err != nil {
		fmt.Println("启动失败:", err)
	}
}
