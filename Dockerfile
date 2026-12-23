# Builds the complete Hearth image from source: the web app, then the server with the web app inside.
# The build stages run natively and cross-compile, so building for another architecture needs no emulation.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json web/.npmrc ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
ARG VERSION=dev
RUN HEARTH_VERSION=${VERSION} npm run build && node scripts/gen-licenses.mjs /src/licenses-web.txt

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
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/hearthctl ./cmd/hearthctl \
 && ./licenses.sh > /out/licenses-server.txt

FROM alpine:3.23
RUN apk upgrade --no-cache \
 && apk add --no-cache ca-certificates \
 && addgroup -S -g 102 app && adduser -S -u 101 -G app app
COPY --from=server /out/hearth /out/hearthctl /usr/local/bin/
COPY LICENSE /usr/share/licenses/hearth/LICENSE
COPY --from=server /out/licenses-server.txt /usr/share/licenses/hearth/third-party-server.txt
COPY --from=web /src/licenses-web.txt /usr/share/licenses/hearth/third-party-web.txt
USER app
EXPOSE 8080
ENTRYPOINT ["hearth"]
