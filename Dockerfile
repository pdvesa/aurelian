FROM golang:1.26.4 AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o api ./cmd/

# Build image has 666 vulnerabilities could use scratch but then cant use healthcheck inside
FROM alpine:3.22

RUN apk add --no-cache curl
WORKDIR /app
COPY --from=builder /app/api .
EXPOSE 8080

ENTRYPOINT ["./api"]