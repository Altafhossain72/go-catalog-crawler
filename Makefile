.PHONY: test race build vet fmt smoke run-replay clean

BINARY := bin/crawler
INPUT ?= output/adidas_jp_men_250.jsonl
OUTPUT ?= output/adidas_jp_men_products.xlsx

fmt:
	gofmt -w cmd internal

vet:
	go vet ./...

test:
	go test -count=1 ./...

race:
	go test -race -count=1 -v ./...

build:
	go build -trimpath -o $(BINARY) ./cmd/crawler

smoke: build
	./$(BINARY) -mode replay \
		-input testdata/fixtures/sample_2_products.jsonl \
		-output bin/smoke_test.xlsx \
		-wal bin/smoke.wal.jsonl \
		-dlq bin/smoke_dlq.jsonl \
		-allow-small -min 1 -max 2

run-replay: build
	./$(BINARY) -mode replay -input $(INPUT) -output $(OUTPUT) -embed-images

clean:
	rm -rf bin output/*.tmp
