FROM golang:1.26.2-alpine AS builder

WORKDIR /src
COPY . .
RUN go build -o /out/account-admin .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates

WORKDIR /app
COPY --from=builder /out/account-admin /usr/local/bin/account-admin

EXPOSE 8088
ENTRYPOINT ["/usr/local/bin/account-admin"]
CMD ["serve", "--listen", "0.0.0.0:8088"]
