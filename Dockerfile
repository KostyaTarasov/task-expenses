FROM golang:1.25-alpine AS go-build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/bot ./cmd/bot

FROM alpine:3.21 AS api
RUN apk add --no-cache tzdata && adduser -D -H -u 10001 app
COPY --from=go-build /out/api /app/api
USER app
EXPOSE 8080
ENTRYPOINT ["/app/api"]

FROM alpine:3.21 AS bot
RUN apk add --no-cache tzdata && adduser -D -H -u 10001 app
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
RUN apk add --no-cache openssl
COPY web/nginx.conf /etc/nginx/conf.d/default.conf
COPY --chmod=755 web/basic-auth.sh /docker-entrypoint.d/05-basic-auth.sh
COPY --from=web-build /web/dist /usr/share/nginx/html
