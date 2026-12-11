PIG ?= pig
GO ?= go
export PIG_HOME ?= $(HOME)/.pig

PACKAGES := auto-session-name cursor-provider pigpen-websearch safe-guard workmux-status
MODULES := $(filter-out pigpen-websearch,$(PACKAGES)) pigpen-websearch/extensions/websearch

.PHONY: check
check:
	@set -e; for dir in $(MODULES); do (cd "$$dir" && GOWORK=off $(GO) test -mod=readonly ./...); done
	$(PIG) install --validate-only --no-approve $(addprefix ./,$(PACKAGES))
