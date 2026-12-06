package semantic_cache

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"google.golang.org/genai"
)

const (
	DefaultDimensions int32   = 768
	DefaultThreshold  float64 = 0.95

	baseName = "semcache"
)

var ErrEmptyEmbedding = errors.New("semantic_cache: model returned no embedding")

type (
	Cache struct {
		embeddingClient *genai.Client
		modelName       string
		dimensions      int32
		redisClient     *redis.Client
		cacheExpire     time.Duration
		threshold       float64
		indexName       string
		keyPrefix       string
	}

	Scope struct {
		TeamID  string
		Model   string
		Context string
	}

	CachePutInput struct {
		Scope
		UserID         string
		ConversationID string
		Prompt         string
		Response       string
		Embedding      []float32
	}

	Hit struct {
		Key        string
		Response   string
		Similarity float64
	}
)

func NewCache(
	embeddingClient *genai.Client,
	modelName string,
	dimensions int32,
	redisClient *redis.Client,
	cacheExpire time.Duration,
	threshold float64,
) *Cache {
	if dimensions <= 0 {
		dimensions = DefaultDimensions
	}
	if threshold <= 0 || threshold > 1 {
		threshold = DefaultThreshold
	}
	// Vectors from different models or dimensions are not comparable, so each
	// combination gets its own index and keys.
	namespace := fmt.Sprintf("%s:%s:%d", baseName, modelName, dimensions)
	return &Cache{
		embeddingClient: embeddingClient,
		modelName:       modelName,
		dimensions:      dimensions,
		redisClient:     redisClient,
		cacheExpire:     cacheExpire,
		threshold:       threshold,
		indexName:       "idx:" + namespace,
		keyPrefix:       namespace + ":",
	}
}

func (sc *Cache) Dimensions() int32 { return sc.dimensions }

func (sc *Cache) EnsureIndex(ctx context.Context) error {
	err := sc.redisClient.FTCreate(ctx, sc.indexName,
		&redis.FTCreateOptions{OnHash: true, Prefix: []any{sc.keyPrefix}},
		&redis.FieldSchema{FieldName: "scope", FieldType: redis.SearchFieldTypeTag},
		&redis.FieldSchema{
			FieldName: "embedding",
			FieldType: redis.SearchFieldTypeVector,
			VectorArgs: &redis.FTVectorArgs{HNSWOptions: &redis.FTHNSWOptions{
				Type:           "FLOAT32",
				Dim:            int(sc.dimensions),
				DistanceMetric: "COSINE",
			}},
		},
	).Err()
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "index already exists") {
		log.Debug().Str("index", sc.indexName).Msg("semantic cache index already exists")
		return nil
	}
	if err != nil {
		log.Error().Err(err).Str("index", sc.indexName).Msg("semantic cache index create failed")
		return fmt.Errorf("semantic_cache: create index: %w", err)
	}
	log.Info().Str("index", sc.indexName).Int32("dimensions", sc.dimensions).Msg("semantic cache index created")
	return nil
}

func (sc *Cache) Get(ctx context.Context, scope Scope, prompt string) (*Hit, []float32, error) {
	start := time.Now()
	vec, err := sc.Embed(ctx, prompt)
	if err != nil {
		log.Warn().Err(err).Str("team", scope.TeamID).Str("model", scope.Model).Msg("semantic cache embed failed")
		return nil, nil, err
	}
	hit, err := sc.search(ctx, scope, vec)
	logEvt := log.Debug().
		Str("team", scope.TeamID).
		Str("model", scope.Model).
		Int("prompt_chars", len(prompt)).
		Dur("latency", time.Since(start))
	switch {
	case err != nil:
		log.Warn().Err(err).Str("team", scope.TeamID).Str("model", scope.Model).Msg("semantic cache search failed")
		return nil, vec, err
	case hit == nil:
		logEvt.Msg("semantic cache miss")
	default:
		logEvt.Str("key", hit.Key).Float64("similarity", hit.Similarity).Msg("semantic cache hit")
	}
	return hit, vec, nil
}

func (sc *Cache) Put(ctx context.Context, input *CachePutInput) error {
	vec := input.Embedding
	if len(vec) == 0 {
		var err error
		if vec, err = sc.Embed(ctx, input.Prompt); err != nil {
			log.Warn().Err(err).Str("team", input.TeamID).Str("model", input.Model).Msg("semantic cache embed failed")
			return err
		}
	}
	if int32(len(vec)) != sc.dimensions {
		return fmt.Errorf("semantic_cache: embedding has %d dimensions, want %d", len(vec), sc.dimensions)
	}

	key, err := sc.constructKey(input.Scope)
	if err != nil {
		return err
	}
	_, err = sc.redisClient.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key,
			"scope", scopeHash(input.Scope),
			"embedding", vectorBytes(vec),
			"response", input.Response,
			"team", input.TeamID,
			"model", input.Model,
			"user", input.UserID,
			"conversation", input.ConversationID,
			"created", time.Now().Unix(),
		)
		if sc.cacheExpire > 0 {
			p.Expire(ctx, key, sc.cacheExpire)
		}
		return nil
	})
	if err != nil {
		log.Warn().Err(err).Str("key", key).Str("team", input.TeamID).Msg("semantic cache store failed")
		return fmt.Errorf("semantic_cache: store: %w", err)
	}
	log.Debug().
		Str("key", key).
		Str("team", input.TeamID).
		Str("model", input.Model).
		Str("user", input.UserID).
		Str("conversation", input.ConversationID).
		Int("response_chars", len(input.Response)).
		Dur("ttl", sc.cacheExpire).
		Msg("semantic cache stored")
	return nil
}

func (sc *Cache) search(ctx context.Context, scope Scope, vec []float32) (*Hit, error) {
	query := fmt.Sprintf("(@scope:{%s})=>[KNN 1 @embedding $vec AS dist]", scopeHash(scope))
	res, err := sc.redisClient.FTSearchWithArgs(ctx, sc.indexName, query, &redis.FTSearchOptions{
		Params:         map[string]any{"vec": vectorBytes(vec)},
		DialectVersion: 2,
		Return:         []redis.FTSearchReturn{{FieldName: "dist"}, {FieldName: "response"}},
		SortBy:         []redis.FTSearchSortBy{{FieldName: "dist", Asc: true}},
		Limit:          1,
	}).Result()
	if err != nil {
		return nil, fmt.Errorf("semantic_cache: search: %w", err)
	}
	if len(res.Docs) == 0 {
		return nil, nil
	}
	doc := res.Docs[0]
	dist, err := strconv.ParseFloat(doc.Fields["dist"], 64)
	if err != nil {
		return nil, fmt.Errorf("semantic_cache: parse distance %q: %w", doc.Fields["dist"], err)
	}
	similarity := 1 - dist
	if similarity < sc.threshold {
		log.Debug().Str("key", doc.ID).Float64("similarity", similarity).Float64("threshold", sc.threshold).Msg("semantic cache nearest below threshold")
		return nil, nil
	}
	return &Hit{Key: doc.ID, Response: doc.Fields["response"], Similarity: similarity}, nil
}

func (sc *Cache) constructKey(scope Scope) (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("semantic_cache: key id: %w", err)
	}
	return sc.keyPrefix + scopeHash(scope) + ":" + hex.EncodeToString(b), nil
}

func (sc *Cache) Embed(ctx context.Context, prompt string) ([]float32, error) {
	resp, err := sc.embeddingClient.Models.EmbedContent(ctx, sc.modelName, genai.Text(prompt), &genai.EmbedContentConfig{
		TaskType:             "SEMANTIC_SIMILARITY",
		OutputDimensionality: genai.Ptr(sc.dimensions),
	})
	if err != nil {
		return nil, fmt.Errorf("semantic_cache: embed: %w", err)
	}
	if resp == nil || len(resp.Embeddings) == 0 || resp.Embeddings[0] == nil || len(resp.Embeddings[0].Values) == 0 {
		return nil, ErrEmptyEmbedding
	}
	vec := resp.Embeddings[0].Values
	if int32(len(vec)) != sc.dimensions {
		return nil, fmt.Errorf("semantic_cache: got %d dimensions, want %d", len(vec), sc.dimensions)
	}
	return normalize(vec), nil
}

func scopeHash(s Scope) string {
	h := sha256.New()
	for _, part := range []string{s.TeamID, s.Model, s.Context} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

func vectorBytes(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(x))
	}
	return b
}

func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return v
	}
	inv := float32(1 / math.Sqrt(sum))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}
