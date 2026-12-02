package link

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"net/url"
	"strings"
	"time"
)

const (
	codeAlphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	codeLen      = 6
	maxRetries   = 5
	defaultLimit = 50
)

// Service 承载业务规则：URL 校验、短码生成、幂等、点击统计。
// 它只依赖 Store 接口，不关心底层是内存、MySQL 还是带缓存的实现。
type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

// Create 生成短码。同一个长链接重复提交时返回同一个短码（幂等）。
func (s *Service) Create(ctx context.Context, rawURL string) (Link, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return Link{}, ErrInvalidURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Link{}, ErrInvalidURL
	}

	hash := sha256Hex(rawURL)

	// 幂等：已经转过就直接返回
	if l, err := s.store.GetByURLHash(ctx, hash); err == nil {
		return l, nil
	}

	for i := 0; i < maxRetries; i++ {
		code, err := randomCode(codeLen)
		if err != nil {
			return Link{}, err
		}
		l, _, err := s.store.Create(ctx, code, rawURL, hash)
		if err == nil {
			return l, nil
		}
		if errors.Is(err, ErrCodeCollision) {
			continue // 换一个短码重试
		}
		return Link{}, err
	}
	return Link{}, ErrCodeCollision
}

// Resolve 查短码并异步累加点击，不阻塞跳转。
func (s *Service) Resolve(ctx context.Context, code string) (Link, error) {
	l, err := s.store.GetByCode(ctx, code)
	if err != nil {
		return Link{}, err
	}

	// 异步计数：失败不影响跳转，也不让用户等
	go func() {
		cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.store.IncrClicks(cctx, code)
	}()

	return l, nil
}

func (s *Service) List(ctx context.Context, limit int) ([]Link, error) {
	if limit <= 0 {
		limit = defaultLimit
	}
	return s.store.List(ctx, limit)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func randomCode(n int) (string, error) {
	out := make([]byte, n)
	max := big.NewInt(int64(len(codeAlphabet)))
	for i := range out {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = codeAlphabet[v.Int64()]
	}
	return string(out), nil
}
