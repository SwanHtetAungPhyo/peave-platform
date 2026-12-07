OAPI_CODEGEN_VERSION ?= v2.7.0
OAPI_CODEGEN         ?= go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@$(OAPI_CODEGEN_VERSION)

SPEC    := api/openapi.yaml
GEN_OUT := internal/api/api.gen.go

ADMIN_OUT := internal/adminapi/adminapi.gen.go

.PHONY: help deps generate generate-admin generate-db migrate gen-clean run

help: ## List targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-12s %s\n", $$1, $$2}'

deps: ## Add runtime deps the generated code imports
	go get github.com/gin-gonic/gin \
		github.com/oapi-codegen/runtime \
		github.com/getkin/kin-openapi \
		github.com/oapi-codegen/gin-middleware
	go mod tidy

generate: $(GEN_OUT) ## Generate gin server, types and embedded spec

$(GEN_OUT): $(SPEC) api/codegen.yaml api/built.overlay.yaml Makefile
	@mkdir -p $(dir $@)
	$(OAPI_CODEGEN) -config api/codegen.yaml $(SPEC)

generate-admin: ## Generate the /admin server and types only
	@mkdir -p $(dir $(ADMIN_OUT))
	$(OAPI_CODEGEN) -generate types,gin,strict-server,spec -include-tags admin -package adminapi -o $(ADMIN_OUT) $(SPEC)

generate-db: ## Generate internal/db from db/schema and db/queries
	sqlc generate

migrate: ## Create or update the tables in the database that DATABASE_URL in .env points to
	@# Every file in db/schema must be safe to run again.
	@go run github.com/joho/godotenv/cmd/godotenv@v1.5.1 sh -c \
		'cat db/schema/*.sql | psql "$${DATABASE_URL:?is not set in .env}" -X -q -v ON_ERROR_STOP=1 --single-transaction -f -'

gen-clean: ## Remove generated code
	rm -f $(GEN_OUT)

run: generate ## Run the API server on :8080 (override with ADDR)
	go run ./cmd/api
