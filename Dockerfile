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
    fuse3 \
    curl \
    && curl -LO https://packages.microsoft.com/repos/microsoft-ubuntu-jammy-prod/pool/main/b/blobfuse2/blobfuse2_2.3.0_ubuntu_22.04_amd64.deb \
    && dpkg -i blobfuse2_2.3.0_ubuntu_22.04_amd64.deb \
    && rm blobfuse2_2.3.0_ubuntu_22.04_amd64.deb \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /bin/omni-blobfuse-mounter /bin/omni-blobfuse-mounter

ENTRYPOINT ["/bin/omni-blobfuse-mounter"]
