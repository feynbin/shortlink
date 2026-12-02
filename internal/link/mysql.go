package link

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
)

// MySQLStore 是生产实现。
// 幂等由 uk_url_hash 保证，短码冲突由 uk_code 保证，都交给数据库，而不是应用层"先查后插"。
type MySQLStore struct {
	db *sql.DB
}

func NewMySQLStore(db *sql.DB) *MySQLStore {
	return &MySQLStore{db: db}
}

func (s *MySQLStore) Create(ctx context.Context, code, url, urlHash string) (Link, bool, error) {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO links (code, url, url_hash) VALUES (?, ?, ?)`,
		code, url, urlHash)
	if err == nil {
		l, gerr := s.GetByCode(ctx, code)
		if gerr != nil {
			return Link{}, false, gerr
		}
		return l, true, nil
	}

	if isDuplicate(err) {
		// 两种可能：同一个 url 被重复提交（幂等），或随机短码撞了（重试）
		if l, gerr := s.GetByURLHash(ctx, urlHash); gerr == nil {
			return l, false, nil
		}
		return Link{}, false, ErrCodeCollision
	}
	return Link{}, false, err
}

func (s *MySQLStore) GetByCode(ctx context.Context, code string) (Link, error) {
	return s.scanOne(ctx,
		`SELECT code, url, created_at, expires_at, clicks FROM links WHERE code = ?`, code)
}

func (s *MySQLStore) GetByURLHash(ctx context.Context, urlHash string) (Link, error) {
	return s.scanOne(ctx,
		`SELECT code, url, created_at, expires_at, clicks FROM links WHERE url_hash = ?`, urlHash)
}

func (s *MySQLStore) scanOne(ctx context.Context, query string, arg any) (Link, error) {
	var (
		l         Link
		expiresAt sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, query, arg).
		Scan(&l.Code, &l.URL, &l.CreatedAt, &expiresAt, &l.Clicks)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	if err != nil {
		return Link{}, err
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		l.ExpiresAt = &t
	}
	return l, nil
}

func (s *MySQLStore) List(ctx context.Context, limit int) ([]Link, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT code, url, created_at, expires_at, clicks
		 FROM links ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Link, 0, limit)
	for rows.Next() {
		var (
			l         Link
			expiresAt sql.NullTime
		)
		if err := rows.Scan(&l.Code, &l.URL, &l.CreatedAt, &expiresAt, &l.Clicks); err != nil {
			return nil, err
		}
		if expiresAt.Valid {
			t := expiresAt.Time
			l.ExpiresAt = &t
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *MySQLStore) IncrClicks(ctx context.Context, code string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE links SET clicks = clicks + 1 WHERE code = ?`, code)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// isDuplicate 判断 MySQL 唯一键冲突（错误码 1062）。
func isDuplicate(err error) bool {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number == 1062
	}
	return false
}

// EnsureSchema 在启动时确保表存在，方便本地和容器环境一次起盘。
// 生产环境应改用迁移工具（golang-migrate 等）。
func EnsureSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS links (
  id         BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  code       VARCHAR(16)  NOT NULL,
  url        VARCHAR(2048) NOT NULL,
  url_hash   CHAR(64)     NOT NULL,
  created_at DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at DATETIME     NULL,
  clicks     BIGINT UNSIGNED NOT NULL DEFAULT 0,
  UNIQUE KEY uk_code (code),
  UNIQUE KEY uk_url_hash (url_hash),
  KEY idx_created_at (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`)
	if err != nil {
		return fmt.Errorf("ensure schema: %w", err)
	}
	return nil
}
