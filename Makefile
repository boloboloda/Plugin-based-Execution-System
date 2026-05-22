.PHONY: all build build-plugins demo test lint lint-fmt lint-vet lint-staticcheck check clean

BIN_HOST    := pbes
PLUGIN_BINS := hello word-counter slow crash report

all: build build-plugins

build:
	@echo "Building host → ./$(BIN_HOST)"
	go build -o $(BIN_HOST) ./cmd/pbes

build-plugins:
	@mkdir -p plugins/bin
	@for p in $(PLUGIN_BINS); do \
	    echo "Building plugin → plugins/bin/$$p"; \
	    go build -o plugins/bin/$$p ./plugins/$$p || exit 1; \
	done

demo: build build-plugins
	@echo "============================================"
	@echo "  1. list  ——  发现所有插件"
	@echo "============================================"
	./$(BIN_HOST) list
	@echo
	@echo "============================================"
	@echo "  2. info word-counter  ——  查看元数据"
	@echo "============================================"
	./$(BIN_HOST) info word-counter
	@echo
	@echo "============================================"
	@echo "  3. run hello  ——  正常执行"
	@echo "============================================"
	./$(BIN_HOST) run hello --data '{"name":"World"}'
	@echo
	@echo "============================================"
	@echo "  4. run slow  ——  触发超时（timeout=1s, sleep=3s, host SIGKILLs the process）"
	@echo "============================================"
	-./$(BIN_HOST) --timeout 1s run slow --data '{"sleep":3}'
	@echo
	@echo "============================================"
	@echo "  5. run crash  ——  插件 panic，host 进程毫发无损"
	@echo "============================================"
	-./$(BIN_HOST) run crash
	@echo
	@echo "============================================"
	@echo "  6. run-all  ——  全量执行 + 汇总"
	@echo "============================================"
	./$(BIN_HOST) --timeout 1s run-all --data '{"text":"hello plugin world","name":"reviewer","sleep":3}'
	@echo
	@echo "============================================"
	@echo "  7. demo_hotreload.sh  ——  auto-reload via FS change"
	@echo "============================================"
	./scripts/demo_hotreload.sh
	@echo
	@echo "============================================"
	@echo "  8. demo_deps.sh  ——  dependency cascading + topo order"
	@echo "============================================"
	./scripts/demo_deps.sh

test:
	go test ./... -count=1

lint: lint-fmt lint-vet lint-staticcheck

lint-fmt:
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "needs gofmt:"; echo "$$out"; exit 1; fi
	@echo "gofmt: ok"

lint-vet:
	go vet ./...

lint-staticcheck:
	@if command -v staticcheck >/dev/null 2>&1; then \
	    pkgs=$$(go list ./...) || exit 1; \
	    staticcheck $$pkgs; \
	else \
	    echo "(staticcheck not installed; skipped — install via:"; \
	    echo "    go install honnef.co/go/tools/cmd/staticcheck@latest)"; \
	fi

check: lint test

clean:
	rm -f $(BIN_HOST)
	rm -rf plugins/bin .pbes
	@echo "cleaned."
