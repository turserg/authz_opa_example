.PHONY: test cover cover-html cover-check

MIN_COVERAGE ?= 40.0
GOCACHE_DIR := $(CURDIR)/.cache/go-build
COVERPKG := ./gen/authz/v1,./internal/app,./internal/authz,./internal/config,./internal/usecase/entity,./internal/usecase/entitiesync,./internal/policy,./internal/storage/opastore,./internal/storage/postgres,./internal/transport/grpcserver,./internal/transport/httpserver
TEST_PKGS := ./internal/app ./internal/usecase/entitiesync ./internal/policy ./internal/usecase/entity ./internal/authz ./internal/config ./internal/storage/opastore ./internal/transport/grpcserver ./internal/transport/httpserver ./internal/projectcov

test:
	mkdir -p $(GOCACHE_DIR)
	GOCACHE=$(GOCACHE_DIR) go test ./...

cover:
	mkdir -p $(GOCACHE_DIR)
	GOCACHE=$(GOCACHE_DIR) go test $(TEST_PKGS) -coverpkg=$(COVERPKG) -coverprofile=coverage.out
	@awk 'NR>1 { key = $$1 " " $$2; stmts[key] = $$2 + 0; if (($$3 + 0) > 0) covered_key[key] = 1 } END { for (k in stmts) { total += stmts[k]; if (covered_key[k]) covered += stmts[k] } printf("total:\t(statements)\t%.1f%%\n", (covered/total)*100) }' coverage.out

cover-html:
	mkdir -p $(GOCACHE_DIR)
	GOCACHE=$(GOCACHE_DIR) go test $(TEST_PKGS) -coverpkg=$(COVERPKG) -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html
	@echo "coverage report: coverage.html"

cover-check: cover
	@total=$$(awk 'NR>1 { key = $$1 " " $$2; stmts[key] = $$2 + 0; if (($$3 + 0) > 0) covered_key[key] = 1 } END { for (k in stmts) { total += stmts[k]; if (covered_key[k]) covered += stmts[k] } printf("%.1f", (covered/total)*100) }' coverage.out); \
	if awk "BEGIN {exit !($$total >= $(MIN_COVERAGE))}"; then \
		echo "coverage $$total% is >= $(MIN_COVERAGE)%"; \
	else \
		echo "coverage $$total% is below $(MIN_COVERAGE)%"; \
		exit 1; \
	fi
