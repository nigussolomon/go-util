.PHONY: tidy swagger check

tidy:
	go mod tidy

swagger:
	swag init -g docs.go -o ./docs --parseInternal --parseDependency

check: tidy swagger
	go vet ./...
	go test ./...
	go build -o /dev/null ./...
