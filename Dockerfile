# Builds the server with the page inside. compose.yaml uses it: docs/own-server.md says how.

# What the server needs around it.
FROM alpine:3.25 AS system
# The certificates are for mail servers and AI services. pg_dump and pg_restore make backups, and must
# be at least as new as the database in compose.yaml. The upgrade brings repairs that are newer than Alpine's image.
RUN apk upgrade --no-cache \
	&& apk add --no-cache ca-certificates tzdata postgresql19-client

# The next two parts run on the processor that builds, also when the image is for another one.
FROM --platform=$BUILDPLATFORM node:26-alpine AS page
WORKDIR /build/web
COPY web/package.json web/pnpm-lock.yaml ./
# Node brings only npm. That gets the pnpm that package.json names.
RUN npm install --global "$(node -p 'require("./package.json").packageManager')" && pnpm install --frozen-lockfile
COPY web ./
RUN pnpm vite build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server
ARG TARGETARCH
WORKDIR /build
COPY go.mod go.sum VERSION* ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web/*.go ./web/
COPY --from=page /build/web/dist ./web/dist
COPY --from=page /build/web/src/design/fonts ./web/src/design/fonts
COPY --from=system /lib/apk/db/installed /installed
# The licenses of the software of others, also of the system. The server shows them, and the image has them as a file.
RUN go build -o /licenses ./cmd/licenses \
	&& GOARCH=$TARGETARCH /licenses image "$(cat VERSION 2>/dev/null || echo dev)" web/dist/licenses.txt /installed
# Only the files of a release have a VERSION.
RUN CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -tags page \
	-ldflags "-X workbench/internal/buildinfo.Version=$(cat VERSION 2>/dev/null || echo dev)" -o /server ./cmd/server

FROM system
RUN adduser -D -H -u 10001 workngn \
	&& install -d -o workngn -g workngn -m 755 /data/password \
	&& install -d -o workngn -g workngn -m 700 /data/secrets /data/files
COPY --from=server /server /usr/local/bin/server
COPY deploy/workngn.sh /usr/local/bin/workngn
COPY LICENSE /usr/share/doc/workngn/LICENSE
COPY --from=server /build/web/dist/licenses.txt /usr/share/doc/workngn/LICENSES-OF-OTHERS.txt
ENV PATH=/usr/libexec/postgresql19:$PATH
ENV PASSWORD_FOLDER=/data/password SECRETS_FOLDER=/data/secrets DATABASE_FOLDER=/data/database FILES_FOLDER=/data/files LISTEN_ADDR=0.0.0.0:8080
USER workngn
EXPOSE 8080
ENTRYPOINT ["workngn"]
CMD ["serve"]
