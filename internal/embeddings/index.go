package embeddings

import (
	"context"
	"math"
	"sort"
	"strings"

	"github.com/equilibristofgo/gojig/internal/pkgs"
)

// Index stores chunks and performs vector cosine similarity search with BM25 fallback.
type Index struct {
	client *Client
	chunks []CodeChunk
	bm25   *pkgs.BM25Index
}

// NewIndex constructs a new in-memory semantic code index.
func NewIndex(client *Client) *Index {
	return &Index{
		client: client,
	}
}

// BuildIndexes processes chunks, generates vector embeddings if client is online, and builds BM25 index.
func (idx *Index) BuildIndexes(ctx context.Context, chunks []CodeChunk) error {
	idx.chunks = make([]CodeChunk, len(chunks))
	copy(idx.chunks, chunks)

	// 1. Prepare BM25 token documents as instant zero-shot fallback
	var docTerms [][]string
	var textsToEmbed []string

	for _, ch := range chunks {
		text := ch.FullText + " " + ch.Package + " " + string(ch.Type)
		docTerms = append(docTerms, pkgs.Tokenize(text))
		textsToEmbed = append(textsToEmbed, ch.FullText)
	}

	idx.bm25 = pkgs.NewBM25Index(docTerms)

	// 2. If client available, compute real vector embeddings in batch
	if idx.client != nil && len(textsToEmbed) > 0 {
		vecs, err := idx.client.EmbedStrings(ctx, textsToEmbed)
		if err == nil && len(vecs) == len(idx.chunks) {
			for i := range idx.chunks {
				idx.chunks[i].Vector = vecs[i]
			}
		}
	}

	return nil
}

// Search ranks chunks by cosine vector similarity if available, or hybrid BM25 + Trigrams.
func (idx *Index) Search(ctx context.Context, query string, limit int) []SearchMatch {
	if len(idx.chunks) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = 5
	}

	// Try Vector Search first if query can be embedded and chunks have vectors
	hasVectors := len(idx.chunks) > 0 && len(idx.chunks[0].Vector) > 0
	if hasVectors && idx.client != nil {
		qVecs, err := idx.client.EmbedStrings(ctx, []string{query})
		if err == nil && len(qVecs) > 0 && len(qVecs[0]) > 0 {
			return idx.vectorSearch(qVecs[0], limit)
		}
	}

	// Graceful Fallback: BM25 + Trigram lexical matching
	return idx.lexicalSearch(query, limit)
}

func (idx *Index) vectorSearch(queryVec []float32, limit int) []SearchMatch {
	var matches []SearchMatch

	for _, ch := range idx.chunks {
		if len(ch.Vector) == 0 {
			continue
		}
		sim := CosineSimilarity(queryVec, ch.Vector)
		matches = append(matches, SearchMatch{
			Chunk:      ch,
			Similarity: float64(sim),
			Reason:     "dense vector cosine similarity",
		})
	}

	sort.Slice(matches, func(i, j int) bool {
		return matches[i].Similarity > matches[j].Similarity
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches
}

func (idx *Index) lexicalSearch(query string, limit int) []SearchMatch {
	qTokens := pkgs.Tokenize(query)
	var matches []SearchMatch

	for i, ch := range idx.chunks {
		bm25Score := idx.bm25.Score(i, qTokens)

		// Bonus for trigram similarity on name or signature
		triBonus := pkgs.TrigramSimilarity(query, ch.Name) * 2.0
		if strings.Contains(strings.ToLower(ch.Doc), strings.ToLower(query)) {
			triBonus += 1.0
		}

		totalScore := bm25Score + triBonus
		if totalScore > 0.001 {
			matches = append(matches, SearchMatch{
				Chunk:      ch,
				Similarity: totalScore,
				Reason:     "sparse BM25 + trigram lexical match",
			})
		}
	}

	sort.Slice(matches, func(i, j int) bool {
		return matches[i].Similarity > matches[j].Similarity
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}
	return matches
}

// CosineSimilarity calculates the dot product between two normalized float32 vectors.
func CosineSimilarity(a, b []float32) float32 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}

	var dot, normA, normB float32
	for i := 0; i < len(a); i++ {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}

	denom := float32(math.Sqrt(float64(normA)) * math.Sqrt(float64(normB)))
	if denom == 0 {
		return 0
	}

	return dot / denom
}
