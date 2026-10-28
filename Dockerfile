FROM golang:1.25-alpine AS go-build
ARG APP_REVISION=unknown
WORKDIR /src
COPY go.mod go.sum* ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/KostyaTarasov/task-expenses/internal/transport/httpapi.BuildCommit=${APP_REVISION}" -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/bot ./cmd/bot

FROM alpine:3.21 AS api
RUN apk add --no-cache tzdata && adduser -D -H -u 10001 app && install -d -o app -m 750 /var/log/task-expenses
COPY --from=go-build /out/api /app/api
USER app
EXPOSE 8080
ENTRYPOINT ["/app/api"]

FROM alpine:3.21 AS bot
RUN apk add --no-cache tzdata && adduser -D -H -u 10001 app && install -d -o app -m 750 /var/log/task-expenses
COPY --from=go-build /out/bot /app/bot
USER app
ENTRYPOINT ["/app/bot"]

FROM node:22-alpine AS web-build
WORKDIR /web
COPY web/package*.json ./
RUN npm ci
COPY web/ .
RUN npm run build

FROM nginx:1.27-alpine AS web
COPY web/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=web-build /web/dist /usr/share/nginx/html
