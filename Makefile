.DEFAULT_GOAL := devserver

.PHONY: devserver
devserver:
	set -a && . ./.development.env && set +a && go run .

.PHONY: fmt
fmt:
	gofmt -w .

.PHONY: lint
lint:
	test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go vet ./...

.PHONY: test
test:
	go test -race -cover ./...

.PHONY: build
build:
	docker build --pull --rm -f Dockerfile -t chat-notifierr:latest .

.PHONY: run
run:
	docker run --rm -it --env-file .development.env -p 127.0.0.1:8000:8080 chat-notifierr:latest
