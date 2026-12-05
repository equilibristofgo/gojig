package embeddings_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/equilibristofgo/gojig/internal/embeddings"
)

// BenchmarkComparativeEvaluation contrasts Vector Embeddings (Dense) vs Native Go BM25 (Sparse).
func TestBenchmarkComparativeEvaluation(t *testing.T) {
	// Sample Go codebase declarations
	chunks := []embeddings.CodeChunk{
		{
			ID:        "auth.go:12:ValidateJWT",
			Type:      embeddings.ChunkFunc,
			Name:      "ValidateJWT",
			Signature: "func ValidateJWT(tokenStr string, secret []byte) (*Claims, error)",
			Doc:       "ValidateJWT verifies cryptographic signature and expiration of bearer tokens.",
			FullText:  "// ValidateJWT verifies cryptographic signature and expiration of bearer tokens.\nfunc ValidateJWT(tokenStr string, secret []byte) (*Claims, error)",
		},
		{
			ID:        "limiter.go:24:TakeToken",
			Type:      embeddings.ChunkMethod,
			Name:      "(TokenBucket).TakeToken",
			Signature: "func (tb *TokenBucket) TakeToken(ctx context.Context) error",
			Doc:       "TakeToken consumes rate limit quota using leaky bucket algorithm.",
			FullText:  "// TakeToken consumes rate limit quota using leaky bucket algorithm.\nfunc (tb *TokenBucket) TakeToken(ctx context.Context) error",
		},
		{
			ID:        "store.go:40:QueryRow",
			Type:      embeddings.ChunkMethod,
			Name:      "(Database).QueryRow",
			Signature: "func (db *Database) QueryRow(query string, args ...any) *Row",
			Doc:       "QueryRow executes a prepared SQL statement against SQLite3 driver.",
			FullText:  "// QueryRow executes a prepared SQL statement against SQLite3 driver.\nfunc (db *Database) QueryRow(query string, args ...any) *Row",
		},
	}

	testQueries := []struct {
		Query          string
		ExpectedTopHit string
		Description    string
	}{
		{
			Query:          "rate limit token bucket",
			ExpectedTopHit: "(TokenBucket).TakeToken",
			Description:    "Exact keyword match",
		},
		{
			Query:          "bearer token expiration signature",
			ExpectedTopHit: "ValidateJWT",
			Description:    "Domain synonym match",
		},
		{
			Query:          "sqlite3 database query",
			ExpectedTopHit: "(Database).QueryRow",
			Description:    "Database storage match",
		},
	}

	// 1. Run Native Go BM25 / Lexical Engine
	t.Log("================================================================")
	t.Log("📊 EVALUATING NATIVE GO BM25 + TRIGRAMS (Zero Contenedores / 0ms)")
	t.Log("================================================================")
	idxBM25 := embeddings.NewIndex(nil)
	_ = idxBM25.BuildIndexes(context.Background(), chunks)

	bm25Success := 0
	startBM25 := time.Now()
	for _, tc := range testQueries {
		res := idxBM25.Search(context.Background(), tc.Query, 1)
		if len(res) > 0 && res[0].Chunk.Name == tc.ExpectedTopHit {
			bm25Success++
			t.Logf("✅ [BM25] '%s' -> %s (Score: %.3f)", tc.Query, res[0].Chunk.Name, res[0].Similarity)
		} else {
			t.Logf("❌ [BM25] '%s' failed to rank %s first", tc.Query, tc.ExpectedTopHit)
		}
	}
	bm25Elapsed := time.Since(startBM25)

	// 2. Run Dense Embeddings Server (if online at :8005)
	t.Log("\n================================================================")
	t.Log("🧠 EVALUATING DENSE VECTOR EMBEDDINGS (OpenVINO bge-large en :8005)")
	t.Log("================================================================")
	embedClient := embeddings.NewClient("http://localhost:8005/v3/embeddings", "embeddings")

	if !embedClient.IsAvailable(context.Background()) {
		t.Log("⚪ Contenedor de Embeddings (:8005) está OFFLINE. (Usa ./start_embeddings.sh para levantarlo)")
		t.Logf("🏆 Resumen comparativo: Go BM25 resolvió %d/%d consultas en %v sin requerir Docker ni GPU.",
			bm25Success, len(testQueries), bm25Elapsed)
		return
	}

	idxDense := embeddings.NewIndex(embedClient)
	if err := idxDense.BuildIndexes(context.Background(), chunks); err != nil {
		t.Fatalf("Failed to embed with dense server: %v", err)
	}

	denseSuccess := 0
	startDense := time.Now()
	for _, tc := range testQueries {
		res := idxDense.Search(context.Background(), tc.Query, 1)
		if len(res) > 0 && res[0].Chunk.Name == tc.ExpectedTopHit {
			denseSuccess++
			t.Logf("✅ [Dense Vector] '%s' -> %s (Cosine: %.3f)", tc.Query, res[0].Chunk.Name, res[0].Similarity)
		} else {
			t.Logf("❌ [Dense Vector] '%s' failed to rank %s first", tc.Query, tc.ExpectedTopHit)
		}
	}
	denseElapsed := time.Since(startDense)

	fmt.Printf("\n🏆 RESULTADO COMPARATIVO:\n- Go BM25: %d/%d aciertos en %v (0 MB VRAM, 0 red)\n- Vector bge-large: %d/%d aciertos en %v (Modelo 1.3GB en contenedor)\n",
		bm25Success, len(testQueries), bm25Elapsed, denseSuccess, len(testQueries), denseElapsed)
}

