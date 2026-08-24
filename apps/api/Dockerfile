FROM golang:1.27.0-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/openedt-api ./apps/api/cmd/api

FROM alpine:3.21
RUN addgroup -S openedt && adduser -S -G openedt openedt \
    && mkdir -p /data/artifacts \
    && chown -R openedt:openedt /data
COPY --from=build /out/openedt-api /openedt-api
USER openedt
EXPOSE 8080
ENTRYPOINT ["/openedt-api"]
