.PHONY: build test vet run clean

BIN := slack-queue-bot

build:
	go build -o $(BIN) .

test:
	go test ./... -count=1

vet:
	go vet ./...

run: build
	./$(BIN)

clean:
	rm -f $(BIN)
