FROM golang:1.21-alpine AS builder

ARG LDFLAGS="-s -w"

RUN apk add --no-cache gcc musl-dev sqlite-dev

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=1 GOOS=linux go build -ldflags="${LDFLAGS} -s -w" -o netman .

FROM alpine:3.19

RUN apk add --no-cache \
    sqlite \
    openssh-client \
    iputils \
    bind-tools \
    net-snmp-tools \
    tzdata \
    ca-certificates

WORKDIR /app

COPY --from=builder /app/netman /app/netman

RUN mkdir -p /data /root/.ssh && \
    chmod 700 /root/.ssh

# Copy SSH key for infrastructure access (rose, dnsx)
COPY id_rsa /root/.ssh/id_rsa
RUN chmod 600 /root/.ssh/id_rsa

EXPOSE 80

VOLUME ["/data"]

ENV DATABASE_PATH=/data/netman.db \
    CONFIG_FILE=/data/config.json \
    PORT=80 \
    SSH_KEY_FILE=/root/.ssh/id_rsa \
    DNS_SERVER=dnsx.gw.lo \
    SNMP_COMMUNITY=public \
    DHCP_SCAN_INTERVAL=300 \
    PING_SCAN_INTERVAL=60 \
    DNS_CHECK_INTERVAL=300 \
    SWITCH_SCAN_INTERVAL=300

CMD ["/app/netman"]
