FROM golang:1.23-alpine AS build

# Keep compile memory modest (useful on small laptops/CI runners).
ENV GOMEMLIMIT=256MiB GOGC=50
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -p 1 -trimpath -ldflags="-s -w" -o /out/target ./cmd/target

FROM alpine:3.20

RUN adduser -D -H -u 10001 app
COPY --from=build /out/target /app/target
USER app
EXPOSE 8080
ENTRYPOINT ["/app/target"]
