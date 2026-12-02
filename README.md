# shortlink

Go 实现的短链接服务：Gin 路由、MySQL 持久化、Redis 读缓存、并发安全、有测试、可一键容器化启动。

## 功能

- 网页版：`http://localhost:8081/` 创建短链、查看列表、复制、跳转
- `POST /shorten`：提交长链接，返回短码（同一链接幂等）
- `GET /:code`：302 跳转到原始链接，并异步累计点击
- `GET /api/links`：按创建时间倒序返回列表
- `GET /healthz`：健康检查

## 一键启动

```bash
docker compose up -d --build
# 浏览器打开 http://localhost:8081
```

包含三个服务：

| 服务 | 镜像 | 作用 |
|---|---|---|
| app | 本地构建 | Shortlink 服务，监听 8081 |
| mysql | mysql:8.4 | 持久化存储，数据卷 `mysql_data` |
| redis | redis:7-alpine | 读缓存，AOF 持久化，数据卷 `redis_data` |

```bash
docker compose logs -f app     # 看日志
docker compose down            # 停止（保留数据）
docker compose down -v         # 停止并删除数据卷
```

## 本地运行（不装 Docker 也能跑）

```bash
# 纯内存，零依赖
go run ./cmd/server

# 接 MySQL（表会在启动时自动创建）
MYSQL_DSN='app:apppass@tcp(127.0.0.1:3306)/shortlink?parseTime=true&charset=utf8mb4&loc=Local' \
  go run ./cmd/server

# 再接 Redis 缓存
MYSQL_DSN='...' REDIS_ADDR='127.0.0.1:6379' go run ./cmd/server
```

环境变量：

| 变量 | 默认 | 说明 |
|---|---|---|
| `ADDR` | `:8081` | 监听地址 |
| `MYSQL_DSN` | 空 | 为空时用内存存储 |
| `REDIS_ADDR` | 空 | 为空时不启用缓存 |
| `INDEX_FILE` | `index.html` | 首页路径 |

## 目录结构

```
cmd/server/            启动装配：配置、连接、路由、优雅退出
internal/link/
  model.go             Link 类型
  store.go             Store 接口（唯一的抽象点）
  memory.go            内存实现，测试用
  mysql.go             MySQL 实现
  cache.go             Redis 缓存装饰器
  service.go           业务：URL 校验、短码生成、幂等、异步计数
  handler.go           HTTP 层
  handler_test.go      接口与并发测试
index.html             前端页面
Dockerfile             多阶段构建
docker-compose.yml     app + mysql + redis
```

## 设计要点

### 1. 幂等写入靠数据库唯一索引

```
❌ SELECT 没查到 → INSERT     并发下两个请求都会漏过去
✅ 唯一索引 + 冲突后回查
```

`url_hash`（`sha256(url)` 的十六进制）建唯一索引，同一个长链接重复提交返回同一短码。

### 2. 短码用随机 base62

自增短码可枚举（`/1`、`/2`、`/3`），别人能爬走全部链接。随机 6 位 base62 有约 568 亿种组合；万一碰撞，靠 `uk_code` 报错后重试，最多 5 次。

### 3. 读路径加 Redis 缓存

跳转是最高频操作。`CachedStore` 是 `Store` 的装饰器：先查缓存，miss 回源 MySQL 并回填，TTL 10 分钟。缓存写失败不影响主流程。

### 4. 点击统计异步化

跳转时用 goroutine 异步 `UPDATE clicks = clicks + 1`，不阻塞用户。失败只丢一次计数，不影响跳转。

### 5. 分层与依赖倒置

`handler` 只依赖 `Service`，`Service` 只依赖 `Store` 接口。测试用内存实现，生产用 MySQL，缓存是装饰器——换存储不改业务代码。

### 6. 优雅退出与连接池

`SetConnMaxLifetime(5m)` 防止连接被 MySQL 的 `wait_timeout` 掐断；启动时 `Ping` 快速失败；收到 SIGTERM 后 `Shutdown` 最多等 10 秒。

## 测试

```bash
go test ./...                  # 单元测试（内存实现）
go test -race ./...            # 竞态检测
go test -race -count=50 ./...  # 重复跑，降低漏检概率
go vet ./...
```

覆盖：

- 创建与跳转
- 幂等（同一 URL 返回同一短码）
- 100 并发创建必须得到 100 个不同短码
- 非法 URL
- 列表倒序

## API 示例

```bash
curl -X POST http://localhost:8081/shorten \
  -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com/some/long/path"}'
# {"code":"aB3xY9","short":"/aB3xY9","url":"https://example.com/some/long/path"}

curl -i http://localhost:8081/aB3xY9
# HTTP/1.1 302 Found
# Location: https://example.com/some/long/path

curl http://localhost:8081/api/links
```

## 已知限制

- 表结构在启动时 `CREATE TABLE IF NOT EXISTS`，未引入迁移工具
- 未做限流与鉴权
- 缓存只缓存读路径，未处理删除/过期（v1 没有删除功能）
- 点击统计使用同步 UPDATE + goroutine，极高并发下应改为 Redis 计数后批量落库