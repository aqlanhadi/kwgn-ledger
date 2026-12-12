# Build from this folder:  docker build -t kwgn-ledger .  (kwgn-cli comes from the module proxy, as go.mod pins it)
FROM node:22-alpine AS ui
RUN corepack enable
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web ./
RUN mkdir -p ../internal/web && pnpm build

FROM golang:1.26-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/internal/web/dist ./internal/web/dist
RUN CGO_ENABLED=0 go build -trimpath -o /kwgn-ledger ./cmd/kwgn-ledger

FROM alpine:3.20
RUN apk add --no-cache tzdata ca-certificates && adduser -D -u 10001 kwgn
USER kwgn
COPY --from=go /kwgn-ledger /usr/local/bin/kwgn-ledger
ENV KWGN_LEDGER_DB=/data/kwgn-ledger.db KWGN_LEDGER_ADDR=0.0.0.0:8484 TZ=Asia/Kuala_Lumpur
VOLUME /data
EXPOSE 8484
# Refuses to start without KWGN_LEDGER_PASSWORD, since it listens beyond loopback.
ENTRYPOINT ["kwgn-ledger"]
CMD ["serve"]
