ARG MINIO_VERSION=RELEASE.2025-10-15T17-29-55Z

FROM golang:1.26.6-alpine AS build
ARG MINIO_VERSION
ENV GOTOOLCHAIN=local
RUN CGO_ENABLED=0 go install -trimpath -ldflags="-s -w" github.com/minio/minio@${MINIO_VERSION}

FROM alpine:3.21
RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 1000 minio \
    && adduser -S -D -H -u 1000 -G minio minio \
    && mkdir -p /data \
    && chown minio:minio /data
COPY --from=build /go/bin/minio /usr/local/bin/minio
USER minio
EXPOSE 9000 9001
ENTRYPOINT ["minio"]
