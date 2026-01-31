.PHONY: build run clean docker deploy delete redeploy

BINARY=netman
IMAGE=netman

build:
	go build -o $(BINARY) .

run: build
	mkdir -p data
	./$(BINARY) -db ./data/netman.db

clean:
	rm -f $(BINARY) *.tar
	rm -rf data/

docker:
	docker build -t $(IMAGE) .

# For rose deployment (arm64)
build-arm64:
	podman build --arch=arm64 -t $(IMAGE) .

deploy:
	python3 deploy_network.py deploy

delete:
	python3 deploy_network.py delete

redeploy:
	python3 deploy_network.py redeploy

upload:
	python3 deploy_network.py build

test:
	go test ./...

deps:
	go mod tidy
