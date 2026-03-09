.PHONY: test cover cover-html cover-check

MIN_COVERAGE ?= 40.0
GOCACHE_DIR := $(CURDIR)/.cache/go-build
COVERPKG := ./gen/authz/v1,./internal/app,./internal/authz,./internal/config,./internal/entitiesync,./internal/policy,./internal/server,./internal/storage/manager,./internal/storage/opastore,./internal/storage/postgres
TEST_PKGS := ./internal/entitiesync ./internal/policy ./internal/projectcov

test:
	go test ./...

cover:
	mkdir -p $(GOCACHE_DIR)
	GOCACHE=$(GOCACHE_DIR) go test $(TEST_PKGS) -coverpkg=$(COVERPKG) -coverprofile=coverage.out
	go tool cover -func=coverage.out | tail -n 1

cover-html:
	mkdir -p $(GOCACHE_DIR)
	GOCACHE=$(GOCACHE_DIR) go test $(TEST_PKGS) -coverpkg=$(COVERPKG) -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html
	@echo "coverage report: coverage.html"

cover-check: cover
	@total=$$(go tool cover -func=coverage.out | awk '/^total:/ {gsub("%", "", $$3); print $$3}'); \
	if awk "BEGIN {exit !($$total >= $(MIN_COVERAGE))}"; then \
		echo "coverage $$total% is >= $(MIN_COVERAGE)%"; \
	else \
		echo "coverage $$total% is below $(MIN_COVERAGE)%"; \
		exit 1; \
	fi
