FROM golang:1.26.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/openedt-worker ./apps/worker/cmd/worker

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/openedt-worker /openedt-worker
USER nonroot:nonroot
ENTRYPOINT ["/openedt-worker"]
