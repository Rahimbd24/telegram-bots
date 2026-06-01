FROM golang:1.21-alpine AS builder

WORKDIR /app

# Copy the source code
COPY . .

# Tidy module to generate go.sum and download dependencies
RUN go mod tidy

# Build the application
RUN go build -o bot .

FROM alpine:latest

WORKDIR /root/

# Copy the binary
COPY --from=builder /app/bot .

# Install CA certificates for making HTTPS requests
RUN apk --no-cache add ca-certificates

CMD ["./bot"]
