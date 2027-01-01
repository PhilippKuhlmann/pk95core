# PK95 Core: one program with the web interface built in. It controls the app containers through the Docker
# socket of the LXC it runs in (see docker-compose.yml).

# ------------------------------------------------------------------- Frontend
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY resources/css resources/css
COPY resources/js resources/js
COPY public/pk95 public/pk95
COPY internal internal
COPY vite.config.js .gitignore ./
RUN npm run build

# --------------------------------------------------------------------- Program
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS program
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal internal
COPY catalog catalog
COPY public public
COPY --from=frontend /app/public/build public/build
# Release version (2.0.0 from the git tag, "main" for main builds), see .github/workflows/docker.yml.
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /pk95core .

# -------------------------------------------------------------------- Runtime
FROM alpine:3.25
ARG VERSION
# Packages fixed since the base image was made. ARG VERSION above makes every release run this anew: without it the
# build cache would keep the packages of the first build.
RUN apk upgrade --no-cache
# uid and gid 82 are www-data, as in the image of 1.x: the files in the volume keep their owner.
# GNU tar packs the backups: the one of BusyBox loses extended attributes and ACLs (internal/apps/volumes.go).
RUN apk add --no-cache ca-certificates tar && adduser -u 82 -S -D -H -G www-data www-data
COPY --from=program /pk95core /usr/local/bin/pk95core

VOLUME ["/app/storage"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD ["pk95core", "health"]
# Starts as root to prepare its files and the Docker socket, then runs as www-data (internal/boot).
ENTRYPOINT ["pk95core"]
