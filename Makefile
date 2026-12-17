.PHONY: web-install web-build web-sync build build-go build-linux build-release install-desktop test test-go test-web dev doctor tf-validate clean

VERSION ?= 0.10.0
LDFLAGS := -s -w -X main.version=$(VERSION)
BINARY := bin/df
LINUX_BINARY := bin/df-linux-amd64
INSTALL_DIR ?= $(HOME)/.local/bin

web-install:
	npm --prefix web ci || npm --prefix web install

web-build:
	npm --prefix web run build
	rm -rf internal/web/dist/*
	cp -R web/dist/. internal/web/dist/

build: web-build
	mkdir -p bin
	go build -trimpath -o $(BINARY) ./cmd/df

build-go:
	mkdir -p bin
	go build -trimpath -o $(BINARY) ./cmd/df

build-linux: web-build
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o $(LINUX_BINARY) ./cmd/df

build-release: web-build
	rm -rf dist
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/df-linux-amd64 ./cmd/df
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/df-linux-arm64 ./cmd/df
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/df-darwin-amd64 ./cmd/df
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/df-darwin-arm64 ./cmd/df
	(cd dist && shasum -a 256 df-* > SHA256SUMS.txt)

install-desktop: build
	mkdir -p $(INSTALL_DIR)
	cp $(BINARY) $(INSTALL_DIR)/df
	chmod +x $(INSTALL_DIR)/df
	$(INSTALL_DIR)/df doctor --local

test-go:
	go test -race -v ./...

test-web:
	npm --prefix web run typecheck
	npm --prefix web test

test: test-go test-web

dev: build
	./$(BINARY) dev --listen 127.0.0.1:8443

doctor: build-go
	./$(BINARY) doctor --local

tf-validate:
	terraform -chdir=infra/terraform fmt -recursive -check
	terraform -chdir=infra/terraform init -backend=false -input=false >/dev/null
	terraform -chdir=infra/terraform validate

clean:
	rm -rf bin web/dist internal/web/dist/* .darkfactory-dev
	touch internal/web/dist/.gitkeep
