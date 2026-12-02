package link

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// Handler 只负责 HTTP 层：解析请求、调用 Service、写响应。
// 业务规则不在这里。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Register 注册路由。indexFile 为空时不注册首页。
func (h *Handler) Register(r *gin.Engine, indexFile string) {
	if indexFile != "" {
		r.StaticFile("/", indexFile)
	}
	r.GET("/healthz", h.Health)
	r.POST("/shorten", h.Shorten)
	r.GET("/api/links", h.List)
	r.GET("/:code", h.Redirect)
}

func (h *Handler) Shorten(c *gin.Context) {
	var req struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体格式错误"})
		return
	}

	l, err := h.svc.Create(c.Request.Context(), req.URL)
	switch {
	case errors.Is(err, ErrInvalidURL):
		c.JSON(http.StatusBadRequest, gin.H{"error": "url 不合法，必须是 http 或 https"})
	case errors.Is(err, ErrCodeCollision):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "短码生成失败，请重试"})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "内部错误"})
	default:
		c.JSON(http.StatusOK, gin.H{"code": l.Code, "url": l.URL, "short": "/" + l.Code})
	}
}

func (h *Handler) Redirect(c *gin.Context) {
	l, err := h.svc.Resolve(c.Request.Context(), c.Param("code"))
	switch {
	case errors.Is(err, ErrNotFound):
		c.String(http.StatusNotFound, "短码不存在")
	case err != nil:
		c.String(http.StatusInternalServerError, "内部错误")
	default:
		c.Redirect(http.StatusFound, l.URL)
	}
}

func (h *Handler) List(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	items, err := h.svc.List(c.Request.Context(), limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "内部错误"})
		return
	}
	if items == nil {
		items = []Link{}
	}
	c.JSON(http.StatusOK, items)
}

func (h *Handler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
