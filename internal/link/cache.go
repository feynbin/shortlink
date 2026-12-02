package link

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
)

// CachedStore 是 Store 的缓存装饰器。
// 只缓存读路径（跳转是最高频操作）；创建时不需要失效，因为短码是新生成的。
type CachedStore struct {
	next Store
	rdb  *redis.Client
	ttl  time.Duration
}

func NewCachedStore(next Store, rdb *redis.Client, ttl time.Duration) *CachedStore {
	return &CachedStore{next: next, rdb: rdb, ttl: ttl}
}

func cacheKey(code string) string { return "link:" + code }

func (c *CachedStore) GetByCode(ctx context.Context, code string) (Link, error) {
	// 先读缓存
	if b, err := c.rdb.Get(ctx, cacheKey(code)).Bytes(); err == nil {
		var l Link
		if json.Unmarshal(b, &l) == nil {
			return l, nil
		}
	}

	// 回源
	l, err := c.next.GetByCode(ctx, code)
	if err != nil {
		return Link{}, err
	}

	// 回填；缓存写失败不影响主流程
	if b, err := json.Marshal(l); err == nil {
		_ = c.rdb.Set(ctx, cacheKey(code), b, c.ttl).Err()
	}
	return l, nil
}

func (c *CachedStore) Create(ctx context.Context, code, url, urlHash string) (Link, bool, error) {
	return c.next.Create(ctx, code, url, urlHash)
}

func (c *CachedStore) GetByURLHash(ctx context.Context, urlHash string) (Link, error) {
	return c.next.GetByURLHash(ctx, urlHash)
}

func (c *CachedStore) List(ctx context.Context, limit int) ([]Link, error) {
	return c.next.List(ctx, limit)
}

func (c *CachedStore) IncrClicks(ctx context.Context, code string) error {
	return c.next.IncrClicks(ctx, code)
}
