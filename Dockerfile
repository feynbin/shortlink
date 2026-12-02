# 构建阶段
FROM golang:1.27-alpine AS build
WORKDIR /src

# 国内网络用 goproxy.cn；海外可删掉这行
ENV GOPROXY=https://goproxy.cn,direct

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# 运行阶段
FROM alpine:latest
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --from=build /out/server /app/server
COPY index.html /app/index.html

ENV INDEX_FILE=/app/index.html
ENV ADDR=:8081
EXPOSE 8081

USER nobody
ENTRYPOINT ["/app/server"]
