# 所有服務共用：docker build --build-arg SERVICE=tweet -f deploy/Dockerfile .
# 一個服務有多個執行檔時以 CMD 指定：--build-arg SERVICE=timeline --build-arg CMD=fanout
# media 需要 ffmpeg：--build-arg SERVICE=media --target ffmpeg
FROM golang:1.27 AS build
ARG SERVICE
ARG CMD=${SERVICE}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN test -n "$SERVICE" && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./services/${SERVICE}/cmd/${CMD}

# 需要 ffmpeg／ffprobe 的服務（media 的影片與 GIF 轉檔）：--target ffmpeg
FROM debian:bookworm-slim AS ffmpeg
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg ca-certificates \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/app /app
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app"]

# 預設（最後一個 stage）：distroless，只有執行檔
FROM gcr.io/distroless/static-debian12:nonroot AS runtime
COPY --from=build /out/app /app
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app"]
