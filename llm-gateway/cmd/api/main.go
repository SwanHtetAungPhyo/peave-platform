package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-contrib/cache/persistence"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/genai"

	"peave.ai.llm.gateway/internal/db"
	"peave.ai.llm.gateway/internal/handlers"
	"peave.ai.llm.gateway/internal/server"
	"peave.ai.llm.gateway/internal/services/complexity_agent"
	"peave.ai.llm.gateway/internal/services/connector"
	geminiconnector "peave.ai.llm.gateway/internal/services/gemini"
	"peave.ai.llm.gateway/internal/services/glm"
	"peave.ai.llm.gateway/internal/services/guardrail"
	"peave.ai.llm.gateway/internal/services/idempotency"
	"peave.ai.llm.gateway/internal/services/limiter"
	"peave.ai.llm.gateway/internal/services/prompt_judge"
	"peave.ai.llm.gateway/internal/services/router"
	semanticcache "peave.ai.llm.gateway/internal/services/semantic-cache"
)

// shutdownTimeout lets the longest answer finish. The extra time is for the checks
// before the model call. The host must wait at least as long before it kills us.
const shutdownTimeout = handlers.ModelTimeout + 10*time.Second

func main() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Fatal("cannot load .env: check its syntax and permissions")
	}

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	guards := guardrail.NewGuards()
	rdb := redis.NewClient(redisOptions())
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		log.Printf("redis unavailable, rate limits are per process and idempotency keys are off: %v", err)
	}
	defer func(rdb *redis.Client) {
		err := rdb.Close()
		if err != nil {
			log.Fatal(err)
		}
	}(rdb)

	limits := &limiter.Limits{
		Default: limiter.Limit{
			Capacity: 60,
			PerSec:   1,
		},
		PerTeam: nil,
	}
	judge := newJudge(context.Background())

	var store db.Querier // without it, chat and /admin return 503
	if url := os.Getenv("DATABASE_URL"); url == "" {
		log.Printf("chat and admin endpoints disabled: DATABASE_URL not set")
	} else {
		// The error is not logged because it can quote the URL.
		pool, err := pgxpool.New(context.Background(), url)
		if err != nil {
			log.Fatal("cannot read DATABASE_URL: check its format")
		}
		defer pool.Close()
		store = db.New(pool)
	}

	memCache := persistence.NewInMemoryStore(time.Second * 10)
	h := handlers.New(
		guards,
		judge,
		idempotency.New(rdb, 0, 0),
		newSemanticCache(context.Background(), rdb),
		newRouter(context.Background()),
		newConnector(context.Background()),
	)
	h.Aliases = modelMap("MODEL_ALIASES")
	r, err := server.New(h, limiter.New(rdb), limits, store, memCache)
	if err != nil {
		log.Fatal(err)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	stop() // a second Ctrl+C exits at once
	log.Printf("shutting down after running requests finish, in at most %s", shutdownTimeout)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// modelMap reads a setting such as "smart=gemini-x,fast=glm-y".
func modelMap(setting string) map[string]string {
	models := map[string]string{}
	for pair := range strings.SplitSeq(os.Getenv(setting), ",") {
		if strings.TrimSpace(pair) == "" {
			continue
		}
		from, to, _ := strings.Cut(pair, "=")
		from, to = strings.TrimSpace(from), strings.TrimSpace(to)
		if from == "" || to == "" {
			log.Fatalf("%s: %q must look like name=model", setting, pair)
		}
		models[from] = to
	}
	return models
}

func redisOptions() *redis.Options {
	opts := &redis.Options{
		Addr:         envOr("REDIS_ADDR", "localhost:6379"),
		Username:     os.Getenv("REDIS_USERNAME"),
		Password:     os.Getenv("REDIS_PASSWORD"),
		DialTimeout:  200 * time.Millisecond,
		ReadTimeout:  100 * time.Millisecond,
		WriteTimeout: 100 * time.Millisecond,
		MaxRetries:   1,
	}
	if os.Getenv("REDIS_TLS") == "true" {
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		opts.DialTimeout = time.Second // the handshake adds round trips
	}
	return opts
}

// newConnector serves the models of every provider that has an API key. It
// returns nil when none has, and chat requests then fail with 502.
func newConnector(ctx context.Context) connector.Connector {
	providers := connector.ByPrefix{}
	if apiKey := envOr("GEMINI_API_KEY", os.Getenv("GOOGLE_API_KEY")); apiKey == "" {
		log.Printf("gemini models disabled: GEMINI_API_KEY not set")
	} else {
		client, err := genai.NewClient(ctx, &genai.ClientConfig{
			APIKey:  apiKey,
			Backend: genai.BackendGeminiAPI,
		})
		if err != nil {
			log.Fatalf("gemini models: client: %v", err)
		}
		gm := geminiconnector.New(client)
		providers["gemini-"], providers["gemma-"] = gm, gm
	}
	if apiKey := os.Getenv("GLM_API_KEY"); apiKey == "" {
		log.Printf("glm models disabled: GLM_API_KEY not set")
	} else {
		providers["glm-"] = glm.New(&http.Client{}, envOr("GLM_BASE_URL", glm.DefaultBaseURL), apiKey)
	}
	if len(providers) == 0 {
		return nil
	}
	fallbacks := modelMap("MODEL_FALLBACKS")
	for model, fallback := range fallbacks {
		if !providers.Serves(fallback) {
			log.Printf("MODEL_FALLBACKS: no configured provider serves %s, the fallback of %s", fallback, model)
		}
	}
	return &connector.Resilient{Next: providers, Fallbacks: fallbacks}
}

// newJudge returns nil without an API key. Suspicious prompts then pass.
func newJudge(ctx context.Context) handlers.PromptJudge {
	apiKey := envOr("GEMINI_API_KEY", os.Getenv("GOOGLE_API_KEY"))
	if apiKey == "" {
		log.Printf("prompt judge disabled, suspicious prompts pass: GEMINI_API_KEY not set")
		return nil
	}
	llm, err := gemini.NewModel(ctx, envOr("JUDGE_MODEL", "gemini-2.5-flash"), &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		log.Fatalf("prompt judge: gemini model: %v", err)
	}
	judge, err := prompt_judge.New(llm)
	if err != nil {
		log.Fatalf("prompt judge: %v", err)
	}
	return judge
}

// newSemanticCache returns nil, which disables caching, unless
// SEMANTIC_CACHE_ENABLED=true and its dependencies are available.
func newSemanticCache(ctx context.Context, rdb *redis.Client) handlers.ResponseCache {
	if os.Getenv("SEMANTIC_CACHE_ENABLED") != "true" {
		return nil
	}
	apiKey := envOr("GEMINI_API_KEY", os.Getenv("GOOGLE_API_KEY"))
	if apiKey == "" {
		log.Printf("semantic cache disabled: GEMINI_API_KEY not set")
		return nil
	}
	ttl, err := time.ParseDuration(envOr("SEMANTIC_CACHE_TTL", "1h"))
	if err != nil || ttl <= 0 {
		log.Fatalf("semantic cache: SEMANTIC_CACHE_TTL must be a positive duration such as 1h")
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  apiKey,
		Backend: genai.BackendGeminiAPI,
	})
	if err != nil {
		log.Fatalf("semantic cache: gemini client: %v", err)
	}
	cache := semanticcache.NewCache(client, envOr("EMBEDDING_MODEL", "gemini-embedding-001"),
		semanticcache.DefaultDimensions, rdb, ttl, semanticcache.DefaultThreshold)
	if err := cache.EnsureIndex(ctx); err != nil {
		log.Printf("semantic cache disabled: %v", err)
		return nil
	}
	return cache
}

// newRouter returns nil, which disables the "auto" model, unless a model is
// configured for every tier. Without an API key it routes with rules only.
func newRouter(ctx context.Context) *router.Router {
	models := router.Models{
		Small:  os.Getenv("ROUTER_MODEL_SMALL"),
		Medium: os.Getenv("ROUTER_MODEL_MEDIUM"),
		Large:  os.Getenv("ROUTER_MODEL_LARGE"),
	}
	if models == (router.Models{}) {
		log.Printf("model router disabled: ROUTER_MODEL_SMALL, ROUTER_MODEL_MEDIUM and ROUTER_MODEL_LARGE not set")
		return nil
	}
	engine, err := router.Default()
	if err != nil {
		log.Fatalf("model router: %v", err)
	}

	var classifier router.Classifier
	if apiKey := envOr("GEMINI_API_KEY", os.Getenv("GOOGLE_API_KEY")); apiKey == "" {
		log.Printf("complexity agent disabled, routing with rules only: GEMINI_API_KEY not set")
	} else {
		llm, err := gemini.NewModel(ctx, envOr("COMPLEXITY_MODEL", "gemini-3.5-flash-lite"), &genai.ClientConfig{
			APIKey:  apiKey,
			Backend: genai.BackendGeminiAPI,
		})
		if err != nil {
			log.Fatalf("complexity agent: gemini model: %v", err)
		}
		if classifier, err = complexity_agent.New(llm); err != nil {
			log.Fatalf("complexity agent: %v", err)
		}
	}

	rt, err := router.NewRouter(engine, classifier, models)
	if err != nil {
		log.Fatalf("model router: %v", err)
	}
	return rt
}
