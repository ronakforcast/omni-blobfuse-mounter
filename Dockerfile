FROM golang:1.22-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/omni-blobfuse-mounter ./cmd/mounter

# Runtime image — blobfuse2 must be installed on the same distro as the host
# (Ubuntu/Debian for AKS nodes). We install it here so the container is self-contained.
FROM ubuntu:22.04
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    gnupg \
    && curl -sSL https://packages.microsoft.com/config/ubuntu/22.04/packages-microsoft-prod.deb -o /tmp/packages-microsoft-prod.deb \
    && dpkg -i /tmp/packages-microsoft-prod.deb \
    && rm /tmp/packages-microsoft-prod.deb \
    && apt-get update && apt-get install -y --no-install-recommends \
    fuse3 \
    blobfuse2 \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /bin/omni-blobfuse-mounter /bin/omni-blobfuse-mounter

ENTRYPOINT ["/bin/omni-blobfuse-mounter"]
