# Builds the complete Hearth image from source: the web app, then the server with the web app inside.
# The build stages run natively and cross-compile, so building for another architecture needs no emulation.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/web/build/ ./internal/webapp/dist/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/hearth ./cmd/hearth \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /out/hearthctl ./cmd/hearthctl

FROM alpine:3.23
RUN apk upgrade --no-cache \
 && apk add --no-cache ca-certificates \
 && addgroup -S -g 102 app && adduser -S -u 101 -G app app
COPY --from=server /out/hearth /out/hearthctl /usr/local/bin/
USER app
EXPOSE 8080
ENTRYPOINT ["hearth"]
