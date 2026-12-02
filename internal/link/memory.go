package link

import (
	"context"
	"sync"
	"time"
)

// MemoryStore 是内存实现，用于单元测试和本地无依赖运行。
// 它和 MySQLStore 遵守同一套并发语义：Create 幂等、code 冲突返回 ErrCodeCollision。
type MemoryStore struct {
	mu     sync.RWMutex
	byCode map[string]Link
	byHash map[string]string // urlHash -> code
	order  []string
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byCode: make(map[string]Link),
		byHash: make(map[string]string),
	}
}

func (m *MemoryStore) Create(ctx context.Context, code, url, urlHash string) (Link, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 幂等：同一个长链接返回已有短码
	if c, ok := m.byHash[urlHash]; ok {
		return m.byCode[c], false, nil
	}
	// 短码撞了，交给上层换一个重试
	if _, ok := m.byCode[code]; ok {
		return Link{}, false, ErrCodeCollision
	}

	l := Link{Code: code, URL: url, CreatedAt: time.Now()}
	m.byCode[code] = l
	m.byHash[urlHash] = code
	m.order = append(m.order, code)
	return l, true, nil
}

func (m *MemoryStore) GetByCode(ctx context.Context, code string) (Link, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l, ok := m.byCode[code]
	if !ok {
		return Link{}, ErrNotFound
	}
	return l, nil
}

func (m *MemoryStore) GetByURLHash(ctx context.Context, urlHash string) (Link, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.byHash[urlHash]
	if !ok {
		return Link{}, ErrNotFound
	}
	return m.byCode[c], nil
}

func (m *MemoryStore) List(ctx context.Context, limit int) ([]Link, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if limit <= 0 || limit > len(m.order) {
		limit = len(m.order)
	}
	out := make([]Link, 0, limit)
	// 倒序：最新的在前
	for i := len(m.order) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, m.byCode[m.order[i]])
	}
	return out, nil
}

func (m *MemoryStore) IncrClicks(ctx context.Context, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.byCode[code]
	if !ok {
		return ErrNotFound
	}
	l.Clicks++
	m.byCode[code] = l
	return nil
}
