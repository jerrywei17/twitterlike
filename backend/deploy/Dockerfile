# 所有服務共用：docker build --build-arg SERVICE=tweet -f deploy/Dockerfile .
# 一個服務有多個執行檔時以 CMD 指定：--build-arg SERVICE=timeline --build-arg CMD=fanout
FROM golang:1.27 AS build
ARG SERVICE
ARG CMD=${SERVICE}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN test -n "$SERVICE" && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./services/${SERVICE}/cmd/${CMD}

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app"]
