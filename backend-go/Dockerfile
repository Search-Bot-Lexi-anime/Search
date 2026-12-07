FROM golang:1.23-alpine AS builder
WORKDIR /src
COPY . .
RUN go mod tidy && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/lexi-api ./cmd/api

FROM gcr.io/distroless/base-debian12:nonroot
COPY --from=builder /out/lexi-api /lexi-api
EXPOSE 8080
ENTRYPOINT ["/lexi-api"]
