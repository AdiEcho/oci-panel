# Stage 1: Build frontend
# 产物是平台无关的静态文件，固定用构建机架构执行，多架构构建时只跑一次
FROM --platform=$BUILDPLATFORM node:24.22.2-alpine AS frontend-builder
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --ignore-scripts
COPY frontend/ ./
RUN npm run build

# Stage 2: Build backend
FROM --platform=$BUILDPLATFORM golang:1.26.10-alpine AS backend-builder
ARG TARGETARCH
WORKDIR /app
COPY go.mod go.sum ./
ENV GOPROXY=https://proxy.golang.org,direct \
    GOSUMDB=sum.golang.org
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -ldflags "-s -w" -o oci-panel main.go

# Stage 3: Final minimal image
FROM alpine:3.24
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=backend-builder /app/oci-panel .
COPY --from=frontend-builder /app/frontend/dist ./frontend/dist
# 镜像内不预置 config.toml，只放示例文件：避免容器未挂载配置时静默使用可猜测的默认账号启动。
# 运行时必须挂载配置（docker-compose.yml 已挂载 ./config.toml:/app/config.toml:ro）；
# 缺少 config.toml 时进程会直接报 "Failed to read config file" 并退出。
COPY config.toml.example ./config.toml.example
EXPOSE 8999
CMD ["./oci-panel"]
