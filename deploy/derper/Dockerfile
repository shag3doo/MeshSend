FROM golang:1.25-alpine AS builder
RUN apk add --no-cache git ca-certificates
RUN go install tailscale.com/cmd/derper@latest

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
COPY --from=builder /go/bin/derper /usr/local/bin/derper
EXPOSE 443/tcp 80/tcp 3478/udp
ENTRYPOINT ["/usr/local/bin/derper"]
