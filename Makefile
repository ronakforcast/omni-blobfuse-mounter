IMAGE_REPO ?= ronakpatildocker/omni-blobfuse-mounter
IMAGE_TAG  ?= $(shell git describe --tags --abbrev=0 2>/dev/null | sed 's/^v//' || echo "0.1.2")
CHART_DIR  := charts/omni-blobfuse-mounter

.PHONY: build test lint docker-build docker-push helm-lint helm-package clean

build:
	go build -o bin/omni-blobfuse-mounter ./cmd/mounter

test:
	go test ./... -v -count=1

lint:
	go vet ./...

docker-build:
	docker build --platform linux/amd64 \
	  -t $(IMAGE_REPO):$(IMAGE_TAG) \
	  -t $(IMAGE_REPO):latest .

docker-push: docker-build
	docker push $(IMAGE_REPO):$(IMAGE_TAG)
	docker push $(IMAGE_REPO):latest

helm-lint:
	helm lint $(CHART_DIR)

helm-package:
	mkdir -p dist
	helm package $(CHART_DIR) -d dist/

clean:
	rm -rf bin/ dist/
