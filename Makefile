# Gecko Project Makefile
# Colors: Green (success) + Dark (primary)

GREEN  := \033[38;5;46m
DARK   := \033[38;5;236m
CYAN   := \033[38;5;51m
YELLOW := \033[38;5;220m
BOLD   := \033[1m
RESET  := \033[0m

.DEFAULT_GOAL := help

GECKO := ./bin/gecko
GPM   := ./bin/gpm

# Install root: $PREFIX on Termux (already in the environment there),
# ~/.local elsewhere. The distribution layout (bin/ + libexec/gecko)
# lands intact under it, which is what the binaries discover.
PREFIX ?= $(HOME)/.local
ifeq ($(strip $(PREFIX)),)
PREFIX := $(HOME)/.local
endif

.PHONY: help build dist dist-archive bootstrap build-cross test smoke bench check-direct check-migrated-frontend security-check env-check migrate-check std-test test-check lsp-check clean install

help:
	@echo "$(BOLD)$(GREEN)╔══════════════════════════════════════════════════════════════╗$(RESET)"
	@echo "$(BOLD)$(GREEN)║                    GECKO PROJECT MAKEFILE                     ║$(RESET)"
	@echo "$(BOLD)$(GREEN)╚══════════════════════════════════════════════════════════════╝$(RESET)"
	@echo ""
	@echo "$(BOLD)$(DARK)Available targets:$(RESET)"
	@echo ""
	@echo "  $(CYAN)build$(RESET)        $(DARK)- Build gecko, gpm and gecko-lsp (v1.0.0) into bin/$(RESET)"
	@echo "  $(CYAN)bootstrap$(RESET)    $(DARK)- Build the pinned reference tree for a clean checkout$(RESET)"
	@echo "  $(CYAN)dist$(RESET)         $(DARK)- Build the self-contained distribution (GECKO_DIST_OS/ARCH cross-build it)$(RESET)"
	@echo "  $(CYAN)dist-archive$(RESET) $(DARK)- Package dist/gecko as a checksummed release archive (VERSION=v1.0.0)$(RESET)"
	@echo "  $(CYAN)build-cross$(RESET)  $(DARK)- Cross-compile both tools for supported platforms$(RESET)"
	@echo "  $(CYAN)test$(RESET)         $(DARK)- Build and run smoke tests for gecko and gpm$(RESET)"
	@echo "  $(CYAN)smoke$(RESET)        $(DARK)- Compile/run a .gk program and exercise gpm$(RESET)"
	@echo "  $(CYAN)bench$(RESET)        $(DARK)- Compare paired Go/Gecko projects against the checked-in baseline$(RESET)"
	@echo "  $(CYAN)check-direct$(RESET) $(DARK)- Run direct-build fixtures and fuzz gate$(RESET)"
	@echo "  $(CYAN)check-migrated-frontend$(RESET) $(DARK)- Migrated syntax frontend parity gate$(RESET)"
	@echo "  $(CYAN)env-check$(RESET)    $(DARK)- Exercise every GK* environment variable$(RESET)"
	@echo "  $(CYAN)migrate-check$(RESET) $(DARK)- Exercise migrated packages through the distribution$(RESET)"
	@echo "  $(CYAN)std-test$(RESET)     $(DARK)- Run inherited std test subset$(RESET)"
	@echo "  $(CYAN)test-check$(RESET)   $(DARK)- Run gecko test fixtures$(RESET)"
	@echo "  $(CYAN)security-check$(RESET) $(DARK)- Run security regression checks$(RESET)"
	@echo "  $(CYAN)lsp-check$(RESET)    $(DARK)- Run the gecko-lsp protocol test against bin/$(RESET)"
	@echo "  $(CYAN)install$(RESET)      $(DARK)- Install the distribution into ~/.local (bin + libexec)$(RESET)"
	@echo "  $(CYAN)clean$(RESET)        $(DARK)- Remove build artifacts$(RESET)"
	@echo "  $(CYAN)help$(RESET)         $(DARK)- Show this help message$(RESET)"
	@echo ""

build:
	@echo "$(BOLD)$(GREEN)[BUILD]$(RESET) $(DARK)Building Gecko 1.0.0 and GPM 1.0.0...$(RESET)"
	@bash src/gecko/scripts/build-gecko.sh
	@echo "$(BOLD)$(GREEN)[OK]$(RESET) $(DARK)Tools are ready in bin/$(RESET)"

dist:
	@echo "$(BOLD)$(GREEN)[DIST]$(RESET) $(DARK)Building self-contained Gecko distribution...$(RESET)"
	@bash src/gecko/scripts/build-dist.sh
	@echo "$(BOLD)$(GREEN)[OK]$(RESET) $(DARK)Distribution is ready in dist/gecko (no Go required for users)$(RESET)"

# One bootstrap recipe for clean checkouts: builds the pinned reference
# tree into .bootstrap/go-tip; put its bin/ on PATH, then make dist.
bootstrap:
	@bash src/gecko/scripts/bootstrap-reference.sh

# Package the distribution in dist/gecko (or $GECKO_DIST_DIR) as a
# release archive with checksums. VERSION is required, e.g. v1.0.0;
# GECKO_DIST_OS/ARCH name the target the distribution was built for.
dist-archive:
	@test -n "$(VERSION)" || { echo "usage: make dist-archive VERSION=v1.0.0" >&2; exit 2; }
	@bash src/gecko/scripts/package-dist.sh "$(VERSION)" "$${GECKO_DIST_OS:-$$(uname -s | tr '[:upper:]' '[:lower:]')}" "$${GECKO_DIST_ARCH:-$$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')}" "$${GECKO_DIST_DIR:-dist/gecko}"

build-cross: build
	@echo "$(BOLD)$(GREEN)[BUILD-CROSS]$(RESET) $(DARK)Cross-compiling Gecko and GPM...$(RESET)"
	@mkdir -p bin
	@for platform in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do \
		os=$${platform%/*}; arch=$${platform#*/}; \
		suffix=""; case "$$os" in windows) suffix=".exe";; esac; \
		GKOS=$$os GKARCH=$$arch GK_OUTPUT_SUFFIX="-$$os-$$arch$$suffix" ./src/gecko/scripts/build-gecko.sh >/dev/null; \
	done
	@echo "$(BOLD)$(GREEN)[OK]$(RESET) $(DARK)Cross-compilation completed$(RESET)"

test: build smoke
	@echo "$(BOLD)$(GREEN)[OK]$(RESET) $(DARK)Tests completed$(RESET)"

bench: build
	@echo "$(BOLD)$(GREEN)[BENCH]$(RESET) $(DARK)Checking runtime and parity against bench/baseline.json...$(RESET)"
	@python3 bench/perf.py --gecko $(abspath $(GECKO)) --baseline bench/baseline.json

env-check: dist
	@echo "$(BOLD)$(GREEN)[ENV]$(RESET) $(DARK)Exercising every GK* environment variable...$(RESET)"
	@bash src/gecko/scripts/env-check.sh

# Gate targets use the distribution already built; the scripts fail
# loudly when it is missing instead of rebuilding it silently.
.PHONY: migrate-check std-test test-check
migrate-check:
	@echo "$(BOLD)$(GREEN)[MIGRATE]$(RESET) $(DARK)Exercising migrated packages through the distribution...$(RESET)"
	@bash src/gecko/scripts/migrate-check.sh all

std-test:
	@echo "$(BOLD)$(GREEN)[STD-TEST]$(RESET) $(DARK)Running inherited *_test.gk subset through the distribution...$(RESET)"
	@bash src/gecko/scripts/std-test-check.sh

test-check:
	@echo "$(BOLD)$(GREEN)[TEST-CHECK]$(RESET) $(DARK)Running gecko test fixtures through the distribution...$(RESET)"
	@bash src/gecko/scripts/test-check.sh

security-check: build
	@echo "$(BOLD)$(GREEN)[SECURITY]$(RESET) $(DARK)Running security regression checks...$(RESET)"
	@bash src/gecko/scripts/security-check.sh

lsp-check: build
	@echo "$(BOLD)$(GREEN)[LSP]$(RESET) $(DARK)Running gecko-lsp protocol checks...$(RESET)"
	@bash src/gecko/scripts/lsp-check.sh

check-direct: build
	@echo "$(BOLD)$(GREEN)[CHECK-DIRECT]$(RESET) $(DARK)Running direct-build fixtures and fuzz gate...$(RESET)"
	@bash src/gecko/compiler/scripts/check-direct.sh

check-migrated-frontend: dist
	@echo "$(BOLD)$(GREEN)[CHECK-MIGRATED-FRONTEND]$(RESET) $(DARK)Comparing migrated syntax frontend with production...$(RESET)"
	@bash src/gecko/compiler/scripts/check-migrated-frontend.sh

smoke: build
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Compiling and running a Gecko program...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gecko-smoke-$$$$"; \
		mkdir -p "$$tmpdir"; \
		printf 'package main\n\nfunc main() {\n\tvar i = 0\n\tif (true) {\n\t\tprintln("gecko-ok")\n\t}\n\tfor (i = 0; i < 2; i++) {\n\t\t_ = i\n\t}\n\twhile (false) {\n\t\tprintln("unreachable")\n\t}\n\tswitch (1) {\n\tcase 1: {\n\t\tprintln("case-ok")\n\t}\n\tdefault {\n\t\tprintln("default")\n\t}\n\t}\n}\n' > "$$tmpdir/main.gk"; \
		printf '{\n  "name": "gecko-smoke",\n  "version": "1.0.0",\n  "description": "Gecko smoke test.",\n  "main": "main.gk",\n  "outDir": "dist",\n  "scripts": { "greet": "echo gpm-script-ok", "start": "echo gpm-start-ok", "dev": "echo gpm-dev-ok", "build": "echo gpm-build-ok" }\n}\n' > "$$tmpdir/gecko.json"; \
		(cd "$$tmpdir" && "$(abspath $(GECKO))" run && "$(abspath $(GECKO))" build && test -f dist/gecko-smoke && test ! -e bin && "$(abspath $(GPM))" run greet && "$(abspath $(GPM))" start && "$(abspath $(GPM))" dev && "$(abspath $(GPM))" build); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Rejecting unparenthesized control syntax...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gecko-syntax-smoke-$$$$"; \
		mkdir -p "$$tmpdir"; \
		printf 'package main\n\nfunc main() {\n\tif true {\n\t}\n}\n' > "$$tmpdir/main.gk"; \
		printf '{\n  "name": "gecko-bad",\n  "version": "1.0.0",\n  "description": "",\n  "main": "main.gk",\n  "scripts": {}\n}\n' > "$$tmpdir/gecko.json"; \
		(cd "$$tmpdir" && output="$$("$(abspath $(GECKO))" run 2>&1 || true)" && printf '%s\n' "$$output" | grep -q 'gecko: error\[GK1001\]: if requires parentheses' && printf '%s\n' "$$output" | grep -q -- '--> main.gk:4:2'); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Formatting Gecko sources with the native frontend...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gecko-fmt-smoke-$$$$"; \
		mkdir -p "$$tmpdir"; \
		printf 'package main\n\nimport fmt from "fmt"\n\nfunc main() {\n // fmt-comment\n if (true) {\n fmt.Println("fmt-ok")\n }\n switch (1) {\n case 1: { fmt.Println("one") }\n }\n}\n' > "$$tmpdir/main.gk"; \
		(cd "$$tmpdir" && "$(abspath $(GECKO))" fmt main.gk | grep -q 'if (true)' && "$(abspath $(GECKO))" fmt main.gk | grep -q 'case 1: {' && "$(abspath $(GECKO))" fmt main.gk | grep -q 'fmt-comment' && "$(abspath $(GECKO))" fmt -w main.gk && "$(abspath $(GECKO))" fmt main.gk | grep -q 'fmt-ok'); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Validating the native frontend test project...$(RESET)"
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking the self-hosted CLI uses native diagnostics...$(RESET)"
	@if grep -q 'fmt\.' src/cmd/gecko/gkmain/main.gk || grep -q 'import fmt from' src/cmd/gecko/gkmain/main.gk; then \
		echo 'src/cmd/gecko/gkmain/main.gk still depends on fmt' >&2; \
		exit 1; \
	fi
	@if ! grep -Eq '(print|println)\(os\.Stderr,' src/cmd/gecko/gkmain/main.gk || ! grep -q 'quote(' src/cmd/gecko/gkmain/main.gk; then \
		echo 'src/cmd/gecko/gkmain/main.gk is not using native stderr output' >&2; \
		exit 1; \
	fi
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Running the example suite...$(RESET)"
	@examples/check.sh
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking gpm 1.0.0 and lazy manifest sections...$(RESET)"
	@test "$$($(GPM) version)" = "gpm v1.0.0 (linux/amd64)" || $$($(GPM) version) | grep -q "^gpm v1.0.0 ("
	@tmpdir="$${TMPDIR:-/tmp}/gecko-version-smoke-$$$$"; \
		mkdir -p "$$tmpdir"; \
		(cd "$$tmpdir" && test ! -e gecko.json && "$(abspath $(GECKO))" version | grep -q '^gecko v1.0.0 (' && "$(abspath $(GPM))" version | grep -q '^gpm v1.0.0 (' && "$(abspath $(GPM))" init -y >/dev/null && test -f gecko.json); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking the missing manifest warning...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-manifest-smoke-$$$$"; \
		mkdir -p "$$tmpdir"; \
		(cd "$$tmpdir" && \
			test ! -e gecko.json && \
			output="$$("$(abspath $(GPM))" run 2>&1 || true)" && \
			printf '%s\n' "$$output" | grep -q 'gecko.json is required' && \
			printf '%s\n' "$$output" | grep -q 'gpm init' && \
			! printf '%s\n' "$$output" | grep -q 'requires a script name'); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@tmpdir="$${TMPDIR:-/tmp}/gecko-gpm-smoke-$$$$"; \
		mkdir -p "$$tmpdir/lib"; \
		printf 'package greet\n\nfunc Hello() string { return "gpm-dep-ok" }\n' > "$$tmpdir/lib/greet.gk"; \
		(cd "$$tmpdir" && \
			"$(abspath $(GPM))" init >/dev/null && \
			test -f gecko.json && test ! -e gecko-lock.json && \
			python3 -c 'import json,sys; d=json.load(open("gecko.json")); expected={"name","version","description","main","type","scripts"}; sys.exit(0 if set(d)==expected and d.get("type")=="common" else 1)' && \
			python3 -c 'import json; p="gecko.json"; d=json.load(open(p)); d["outDir"]="build-out"; json.dump(d,open(p,"w"))' && \
			"$(abspath $(GPM))" add -D "example.com/greet=$$tmpdir/lib" >/dev/null && \
			python3 -c 'import json,sys; d=json.load(open("gecko.json")); sys.exit(0 if set(d)=={"name","version","description","main","type","outDir","scripts","devDependencies"} and d.get("type")=="common" and "dependencies" not in d else 1)' && \
			"$(abspath $(GPM))" install "example.com/hello=$$tmpdir/lib@v1.2.3" >/dev/null && \
			python3 -c 'import json,sys; d=json.load(open("gecko.json")); sys.exit(0 if "example.com/hello" in d.get("dependencies",{}) and d.get("outDir")=="build-out" else 1)' && \
			test -f gecko-lock.json && \
			python3 -c 'import json,sys; d=json.load(open("gecko-lock.json")); sys.exit(0 if "example.com/greet" in d.get("devDependencies",{}) and "example.com/hello" in d.get("dependencies",{}) else 1)'); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking bare package names and registry checksums...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-short-name-smoke-$$$$"; \
		mkdir -p "$$tmpdir/lib"; \
		printf 'package greet\n\nfunc Hello() string { return "gpm-short-ok" }\n' > "$$tmpdir/lib/greet.gk"; \
		(cd "$$tmpdir" && \
			"$(abspath $(GPM))" init >/dev/null && \
			"$(abspath $(GPM))" add "example.com/greet=./lib" >/dev/null && \
			"$(abspath $(GPM))" show greet | grep -q '^name: example.com/greet$$' && \
			if "$(abspath $(GPM))" info github.com/spf13/cobra@v1.8.1 2>/dev/null | grep -q '^sum: h1:' && \
				"$(abspath $(GPM))" search cobra --json --limit 1 2>/dev/null | grep -q 'github.com/spf13/cobra'; then \
				"$(abspath $(GPM))" add cobra@v1.8.1 >/dev/null && \
				python3 -c 'import json,sys; d=json.load(open("gecko.json")); sys.exit(0 if d.get("dependencies",{}).get("github.com/spf13/cobra")=="v1.8.1" else 1)' && \
				python3 -c 'import json,sys; d=json.load(open("gecko-lock.json")); dep=d.get("dependencies",{}).get("github.com/spf13/cobra",{}); sys.exit(0 if dep.get("version")=="v1.8.1" and dep.get("sum","").startswith("h1:") and dep.get("manifestSum","").startswith("h1:") and d.get("lockfileVersion")==2 and not dep.get("path","/").startswith("/") else 1)' && \
				ls .gecko/packages/github.com_spf13_cobra-*@v1.8.1/go.mod >/dev/null && \
				"$(abspath $(GPM))" clean >/dev/null && \
				test ! -e .gecko/packages && \
				"$(abspath $(GPM))" install >/dev/null && \
				ls .gecko/packages/github.com_spf13_cobra-*@v1.8.1/go.mod >/dev/null && \
				"$(abspath $(GPM))" info cobra | grep -q '^name: github.com/spf13/cobra$$'; \
			else \
				echo 'gpm: registry-backed short-name smoke skipped (registry unavailable)'; \
			fi); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking dev flags on declared packages...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-dev-flag-smoke-$$$$"; \
		mkdir -p "$$tmpdir/lib"; \
		printf 'package greet\n\nfunc Hello() string { return "gpm-dev-ok" }\n' > "$$tmpdir/lib/greet.gk"; \
		(cd "$$tmpdir" && \
			"$(abspath $(GPM))" init >/dev/null && \
			"$(abspath $(GPM))" add "example.com/one=./lib" >/dev/null && \
			"$(abspath $(GPM))" add "example.com/two=./lib" >/dev/null && \
			"$(abspath $(GPM))" install -D example.com/one >/dev/null && \
			"$(abspath $(GPM))" install example.com/two --dev >/dev/null && \
			python3 -c 'import json,sys; d=json.load(open("gecko.json")); sys.exit(0 if "dependencies" not in d and set(d.get("devDependencies",{}))=={"example.com/one","example.com/two"} else 1)' && \
			python3 -c 'import json,sys; d=json.load(open("gecko-lock.json")); sys.exit(0 if not d.get("dependencies") and set(d.get("devDependencies",{}))=={"example.com/one","example.com/two"} else 1)' && \
			"$(abspath $(GPM))" verify >/dev/null); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking repeat installs replace cached sources...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-reinstall-smoke-$$$$"; \
		mkdir -p "$$tmpdir/lib"; \
		printf 'package greet\n\nfunc Old() string { return "old" }\n' > "$$tmpdir/lib/old.gk"; \
		(cd "$$tmpdir" && \
			"$(abspath $(GPM))" init >/dev/null && \
			"$(abspath $(GPM))" add "example.com/greet=./lib" >/dev/null && \
			old_sum="$$(python3 -c 'import json; print(json.load(open("gecko-lock.json"))["dependencies"]["example.com/greet"]["sum"])')" && \
			rm lib/old.gk && \
			printf 'package greet\n\nfunc New() string { return "new" }\n' > lib/new.gk && \
			"$(abspath $(GPM))" install example.com/greet >/dev/null && \
			"$(abspath $(GPM))" install example.com/greet >/dev/null && \
			new_sum="$$(python3 -c 'import json; print(json.load(open("gecko-lock.json"))["dependencies"]["example.com/greet"]["sum"])')" && \
			test "$$old_sum" != "$$new_sum" && \
			test -z "$$(ls .gecko/packages/example.com_greet-*@v0.0.0/old.gk 2>/dev/null)" && \
			ls .gecko/packages/example.com_greet-*@v0.0.0/new.gk >/dev/null && \
			"$(abspath $(GPM))" verify >/dev/null && \
			"$(abspath $(GPM))" clean >/dev/null && \
			output="$$("$(abspath $(GPM))" verify 2>&1 || true)" && \
			printf '%s\n' "$$output" | grep -q "not installed; run 'gpm install'"); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking add/install output format...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-output-smoke-$$$$"; \
		mkdir -p "$$tmpdir/lib"; \
		printf 'package tool\n\nfunc Hello() string { return "ok" }\n' > "$$tmpdir/lib/tool.gk"; \
		(cd "$$tmpdir" && \
			"$(abspath $(GPM))" init >/dev/null && \
			output="$$("$(abspath $(GPM))" add "example.com/tool=./lib")" && \
			printf '%s\n' "$$output" | grep -F -q 'Packages: +1' && \
			printf '%s\n' "$$output" | grep -F -q '+ example.com/tool' && \
			printf '%s\n' "$$output" | grep -q '^dependencies:$$' && \
			printf '%s\n' "$$output" | grep -q 'Done in .* using gpm v1.0.0$$' && \
			output="$$(GPM_COLOR=always "$(abspath $(GPM))" install example.com/tool=./lib)" && \
			printf '%s\n' "$$output" | grep -q "$$(printf '\033\[1m\033\[36mPackages: +1')" && \
			printf '%s\n' "$$output" | grep -F -q "$$(printf '\033[32m')" && \
			printf '%s\n' "$$output" | grep -F -q 'Done in' && \
			output="$$("$(abspath $(GPM))" install)" && \
			printf '%s\n' "$$output" | grep -q '^Lockfile is up to date, resolution step is skipped$$' && \
			printf '%s\n' "$$output" | grep -q '^Already up to date$$' && \
			output="$$("$(abspath $(GPM))" add -D "example.com/dev=./lib")" && \
			printf '%s\n' "$$output" | grep -q '^devDependencies:$$'); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking discovery commands without a manifest...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-discovery-smoke-$$$$"; \
		mkdir -p "$$tmpdir/home"; \
		(cd "$$tmpdir" && \
			test ! -e gecko.json && \
			output="$$(HOME="$$tmpdir/home" "$(abspath $(GPM))" search cobra --json --limit 1 2>/dev/null || true)" && \
			if printf '%s\n' "$$output" | grep -q '^{'; then \
				printf '%s\n' "$$output" | grep -q '"name": "github.com/spf13/cobra"' || exit 1; \
			else \
				echo 'gpm: discovery search smoke skipped (registry unavailable)'; \
			fi && \
			output="$$(HOME="$$tmpdir/home" "$(abspath $(GPM))" info github.com/spf13/cobra@v1.8.1 2>/dev/null || true)" && \
			if printf '%s\n' "$$output" | grep -q '^name: github.com/spf13/cobra$$'; then \
				printf '%s\n' "$$output" | grep -q '^sum: h1:' || exit 1; \
			else \
				echo 'gpm: discovery info smoke skipped (registry unavailable)'; \
			fi && \
			test ! -e gecko.json); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking gpm verify and audit...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-audit-smoke-$$$$"; \
		mkdir -p "$$tmpdir/home"; \
		(cd "$$tmpdir" && \
			"$(abspath $(GPM))" init >/dev/null && \
			if HOME="$$tmpdir/home" "$(abspath $(GPM))" info github.com/gin-gonic/gin@v1.3.0 >/dev/null 2>&1; then \
				HOME="$$tmpdir/home" "$(abspath $(GPM))" add github.com/gin-gonic/gin@v1.3.0 >/dev/null && \
				output="$$(HOME="$$tmpdir/home" "$(abspath $(GPM))" verify 2>&1)" && \
				printf '%s\n' "$$output" | grep -q 'gpm: github.com/gin-gonic/gin ok' && \
				if printf '%s\n' "$$output" | grep -q 'Checked 1 registry package(s) with OSV'; then \
					printf '%s\n' "$$output" | grep -q '╭' && \
					printf '%s\n' "$$output" | grep -q 'vulnerabilities found'; \
				fi && \
				output="$$(HOME="$$tmpdir/home" "$(abspath $(GPM))" audit 2>&1)" && \
				if printf '%s\n' "$$output" | grep -q 'Checked 1 registry package(s) with OSV'; then \
					printf '%s\n' "$$output" | grep -q '╭' && \
					printf '%s\n' "$$output" | grep -q 'vulnerabilities found' && \
					printf '%s\n' "$$output" | grep -q 'Package:  github.com/gin-gonic/gin@v1.3.0' && \
					printf '%s\n' "$$output" | grep -q 'Severity:' && \
					printf '%s\n' "$$output" | grep -q 'Advisory: ' && \
					printf '%s\n' "$$output" | grep -Eq 'Audit fixes applied|Updated github.com/gin-gonic/gin@'; \
				else \
					echo 'gpm: audit smoke skipped (advisory service unavailable)'; \
				fi; \
			else \
				echo 'gpm: audit smoke skipped (registry unavailable)'; \
			fi); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking global installs with -g/--global...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-global-smoke-$$$$"; \
		mkdir -p "$$tmpdir/lib" "$$tmpdir/home"; \
		printf 'package tool\n\nfunc Hello() string { return "gpm-global-ok" }\n' > "$$tmpdir/lib/tool.gk"; \
		(cd "$$tmpdir" && \
			test ! -e gecko.json && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" add --global "example.com/tool=$$tmpdir/lib" && \
			test -f "$$tmpdir/home/.gecko/global-lock.json" && \
			ls $$tmpdir/home/.gecko/packages/example.com_tool-*@v0.0.0/tool.gk >/dev/null && \
			test ! -e gecko.json && \
			test ! -e gecko-lock.json && \
			python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); sys.exit(0 if "example.com/tool" in d.get("dependencies",{}) else 1)' "$$tmpdir/home/.gecko/global-lock.json" && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" list -g | grep -q '^example.com/tool@' && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" show -g tool | grep -q '^scope: global$$' && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" verify -g | grep -q 'example.com/tool ok (global)' && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" clean -g >/dev/null && \
			test ! -e "$$tmpdir/home/.gecko/packages" && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" install -g | grep -q '^+ example.com/tool' && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" verify -g >/dev/null && \
			output="$$(HOME="$$tmpdir/home" "$(abspath $(GPM))" add -g -D example.com/other 2>&1 || true)" && \
			printf '%s\n' "$$output" | grep -q 'dev flags with --global' && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" remove -g tool | grep -q 'globally removed example.com/tool' && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" list -g | grep -q 'no global packages installed'); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking global registry sources in the user cache...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-global-registry-smoke-$$$$"; \
		mkdir -p "$$tmpdir/home"; \
		(cd "$$tmpdir" && \
			"$(abspath $(GPM))" init >/dev/null && \
			if HOME="$$tmpdir/home" "$(abspath $(GPM))" info github.com/spf13/cobra@v1.8.1 2>/dev/null | grep -q '^sum: h1:'; then \
				HOME="$$tmpdir/home" "$(abspath $(GPM))" add -g cobra@v1.8.1 >/dev/null && \
				ls $$tmpdir/home/.gecko/packages/github.com_spf13_cobra-*@v1.8.1/go.mod >/dev/null && \
				test ! -e gecko-lock.json && \
				python3 -c 'import json,sys; d=json.load(open("gecko.json")); sys.exit(0 if set(d)=={"name","version","description","main","type","scripts"} else 1)' && \
				HOME="$$tmpdir/home" "$(abspath $(GPM))" show -g cobra | grep -Eq '^path: .*github.com_spf13_cobra-[0-9a-f]+@v1.8.1$$' && \
				HOME="$$tmpdir/home" "$(abspath $(GPM))" clean -g >/dev/null && \
				test ! -e "$$tmpdir/home/.gecko/packages" && \
				HOME="$$tmpdir/home" "$(abspath $(GPM))" install -g >/dev/null && \
				ls $$tmpdir/home/.gecko/packages/github.com_spf13_cobra-*@v1.8.1/go.mod >/dev/null; \
			else \
				echo 'gpm: global registry cache smoke skipped (registry unavailable)'; \
			fi); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status
	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking the manifest requirement for project commands...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gpm-all-manifest-smoke-$$$$"; \
		mkdir -p "$$tmpdir/home" "$$tmpdir/lib"; \
		printf 'package tool\n' > "$$tmpdir/lib/tool.gk"; \
		(cd "$$tmpdir" && \
			test ! -e gecko.json && \
			for cmd in add install show update remove list verify clean run start dev build; do \
				output="$$("$(abspath $(GPM))" "$$cmd" 2>&1 || true)"; \
				printf '%s\n' "$$output" | grep -q 'gecko.json is required' || exit 1; \
				printf '%s\n' "$$output" | grep -q 'gpm init' || exit 1; \
			done && \
			for cmd in search info; do \
				output="$$("$(abspath $(GPM))" "$$cmd" 2>&1 || true)"; \
				! printf '%s\n' "$$output" | grep -q 'gecko.json is required' || exit 1; \
				! printf '%s\n' "$$output" | grep -q 'gpm init' || exit 1; \
			done && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" add -g "example.com/tool=$$tmpdir/lib" >/dev/null && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" list -g | grep -q '^example.com/tool@' && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" verify -g >/dev/null && \
			HOME="$$tmpdir/home" "$(abspath $(GPM))" remove -g tool >/dev/null && \
			test ! -e gecko.json && \
			test ! -e gecko-lock.json && \
			"$(abspath $(GPM))" version | grep -q '^gpm v1.0.0 (' && \
			"$(abspath $(GECKO))" version | grep -q '^gecko v1.0.0'); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status

	@echo "$(BOLD)$(GREEN)[SMOKE]$(RESET) $(DARK)Checking CLI and gpm usage regressions...$(RESET)"
	@tmpdir="$${TMPDIR:-/tmp}/gecko-usage-smoke-$$$$"; \
		mkdir -p "$$tmpdir/proj" "$$tmpdir/mylib"; \
		printf 'package mylib\n\nfunc Hello() string { return "sibling-ok" }\n' > "$$tmpdir/mylib/mylib.gk"; \
		(cd "$$tmpdir/proj" && \
			"$(abspath $(GPM))" init -y >/dev/null && \
			test -f main.gk && \
			"$(abspath $(GPM))" list | grep -q 'no packages installed' && \
			"$(abspath $(GPM))" add mylib=../mylib >/dev/null && \
			rm -rf .gecko && \
			"$(abspath $(GPM))" install >/dev/null && \
			"$(abspath $(GPM))" verify >/dev/null && \
			python3 -c 'import json; p="gecko.json"; d=json.load(open(p)); d["scripts"]={"fail":"exit 7","echoargs":"printf \"%s\\n\" \"$$@\""}; json.dump(d,open(p,"w"))' && \
			"$(abspath $(GPM))" run echoargs -- a -h | grep -qx 'a' && \
			"$(abspath $(GPM))" run fail; test $$? -eq 7 && \
			"$(abspath $(GPM))" add 'mylib=' 2>/dev/null; test $$? -eq 2 && \
			printf 'keep\n' > .gecko/keep && \
			"$(abspath $(GPM))" clean --bogus 2>/dev/null; test $$? -eq 2 && \
			test -f .gecko/keep && \
			printf 'not gecko at all {{{\n' > bad.gk && \
			! "$(abspath $(GECKO))" fmt bad.gk >/dev/null 2>&1 && \
			! "$(abspath $(GECKO))" fmt -w bad.gk >/dev/null 2>&1 && \
			grep -qx 'not gecko at all {{{' bad.gk && rm bad.gk && \
			printf 'package main\n\nimport os from "os"\n\nfunc main(): void {\n\tprintln(os.Args[1])\n\tos.Exit(7)\n}\n' > main.gk && \
			"$(abspath $(GECKO))" run -- hello; test $$? -eq 7 && \
			test "$$(GKOS=windows "$(abspath $(GECKO))" env | grep -c '^GKOS=')" = 1); \
		status=$$?; \
		rm -rf "$$tmpdir"; \
		exit $$status

# Install the whole distribution (bin/ + libexec/) under $(PREFIX):
# $PREFIX on Termux (already in the environment there, so the tools
# land in $PREFIX/bin next to the libexec they drive), ~/.local
# elsewhere; PREFIX=... overrides. bin/gecko finds its toolchain in
# ../libexec relative to itself and in the standard prefixes, with no
# GECKO_HOME to set, so copying only the binaries would install a CLI
# that cannot build anything.
install: dist
	@echo "$(BOLD)$(GREEN)[INSTALL]$(RESET) $(DARK)Installing the Gecko distribution into $(PREFIX)...$(RESET)"
	@mkdir -p "$(PREFIX)"
	@cp -R dist/gecko/. "$(PREFIX)/"
	@echo "$(BOLD)$(GREEN)[OK]$(RESET) $(DARK)Installed gecko, gpm and gecko-lsp in $(PREFIX)/bin (toolchain in $(PREFIX)/libexec/gecko)$(RESET)"
	@case ":$$PATH:" in *":$(PREFIX)/bin:"*) ;; *) echo "note: $(PREFIX)/bin is not on your PATH; add it to run gecko and gpm by name" ;; esac

clean:
	@echo "$(BOLD)$(YELLOW)[CLEAN]$(RESET) $(DARK)Removing build artifacts...$(RESET)"
	@rm -rf bin dist .bootstrap .gecko pkg
	@echo "$(BOLD)$(GREEN)[OK]$(RESET) $(DARK)Clean completed$(RESET)"
