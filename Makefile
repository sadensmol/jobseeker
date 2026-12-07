DEV_ENV ?= $(HOME)/.config/jobseeker/dev.env

# Local run against the dev Slack app. The recipe sources the env file in a subshell and never prints it.
define LOCAL_ENV
test -f "$(DEV_ENV)" || { echo "Missing $(DEV_ENV). Create it from deploy/dev.env.example (README, section Slack app)." >&2; exit 1; }; \
mkdir -p "$(CURDIR)/.scratch/dev-data" "$(CURDIR)/.scratch/agent"; \
set -a; . "$(DEV_ENV)"; set +a; \
export JOBSEEKER_DATA_DIR="$(CURDIR)/.scratch/dev-data" JOBSEEKER_AGENT_DIR="$(CURDIR)/.scratch/agent"
endef

TAG ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)

# The deploy script reaches the board as JOBSEEKER_BOARD_HOST (<user>@<board-host>).
# Unset, it comes from a file outside the repo.
JOBSEEKER_BOARD_HOST ?= $(shell cat "$(HOME)/.config/jobseeker/board-host" 2>/dev/null)
export JOBSEEKER_BOARD_HOST

.PHONY: build test lint image run-local deploy-ci upwork-login secret-scan

build:
	go build -ldflags "-X main.version=$(TAG)" -o bin/jobseeker ./cmd/jobseeker

test:
	go test ./... -race -count=1

lint:
	go vet ./...

image:
	docker build --platform linux/arm64 --build-arg TAG=$(TAG) -t ghcr.io/sadensmol/jobseeker:local-$(TAG) .

run-local:
	@$(LOCAL_ENV); \
	go run ./cmd/jobseeker serve

deploy-ci:
	deploy/deploy-ci.sh

upwork-login:
	deploy/upwork-login.sh

secret-scan:
	docker run --rm -v "$(CURDIR)":/repo ghcr.io/gitleaks/gitleaks:v8.30.1 git -v /repo
