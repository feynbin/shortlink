package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"

	"gintest/internal/link"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	addr := env("ADDR", ":8081")
	dsn := os.Getenv("MYSQL_DSN")
	redisAddr := os.Getenv("REDIS_ADDR")
	indexFile := env("INDEX_FILE", "index.html")
	cacheTTL := 10 * time.Minute

	// 默认内存实现，本地无依赖也能跑；有 MySQL_DSN 时自动切换
	var store link.Store = link.NewMemoryStore()
	log.Println("storage: memory（设置 MYSQL_DSN 可切换 MySQL）")

	if dsn != "" {
		db, err := sql.Open("mysql", dsn)
		if err != nil {
			log.Fatalf("open mysql: %v", err)
		}
		db.SetMaxOpenConns(25)
		db.SetMaxIdleConns(25)
		db.SetConnMaxLifetime(5 * time.Minute)

		pingCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err = db.PingContext(pingCtx)
		cancel()
		if err != nil {
			log.Fatalf("ping mysql: %v", err)
		}

		initCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err = link.EnsureSchema(initCtx, db)
		cancel()
		if err != nil {
			log.Fatalf("init schema: %v", err)
		}

		defer db.Close()
		store = link.NewMySQLStore(db)
		log.Println("storage: mysql")
	}

	if redisAddr != "" {
		rdb := redis.NewClient(&redis.Options{Addr: redisAddr})
		pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := rdb.Ping(pingCtx).Err()
		cancel()
		if err != nil {
			log.Fatalf("ping redis: %v", err)
		}
		defer rdb.Close()

		store = link.NewCachedStore(store, rdb, cacheTTL)
		log.Println("cache: redis")
	}

	svc := link.NewService(store)
	h := link.NewHandler(svc)

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	h.Register(r, indexFile)

	srv := &http.Server{Addr: addr, Handler: r}
	go func() {
		log.Printf("listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	// 优雅退出：收到信号后最多等 10 秒，让在途请求处理完
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("shutting down…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	log.Println("bye")
}
