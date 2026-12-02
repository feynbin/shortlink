package link

import (
	"context"
	"errors"
)

var (
	// ErrNotFound 表示短码不存在。
	ErrNotFound = errors.New("link not found")
	// ErrCodeCollision 表示随机短码撞了，调用方应重试。
	ErrCodeCollision = errors.New("code collision")
	// ErrInvalidURL 表示传入的链接不合法。
	ErrInvalidURL = errors.New("invalid url")
)

// Store 是持久化层的唯一抽象点。
// 内存实现用于测试，MySQL 实现用于生产，缓存层是它的装饰器。
type Store interface {
	// Create 写入一条记录。
	// 若 urlHash 已存在，返回已有记录且 created=false（幂等）。
	// 若 code 冲突，返回 ErrCodeCollision。
	Create(ctx context.Context, code, url, urlHash string) (l Link, created bool, err error)

	// GetByCode 按短码查询，不存在返回 ErrNotFound。
	GetByCode(ctx context.Context, code string) (Link, error)

	// GetByURLHash 按长链接哈希查询，不存在返回 ErrNotFound。
	GetByURLHash(ctx context.Context, urlHash string) (Link, error)

	// List 按创建时间倒序返回，最多 limit 条。
	List(ctx context.Context, limit int) ([]Link, error)

	// IncrClicks 访问计数加一。
	IncrClicks(ctx context.Context, code string) error
}
