package embeddings_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/equilibristofgo/gojig/internal/embeddings"
)

func TestExtractChunksFromDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	code := `package service

import "context"

// Task represents a persistent unit of work.
type Task struct {
	ID    string
	Title string
}

// TaskRepository defines storage methods.
type TaskRepository interface {
	Save(ctx context.Context, t *Task) error
	FindByID(ctx context.Context, id string) (*Task, error)
}

// CreateTask registers a new task with validation.
func CreateTask(ctx context.Context, title string) (*Task, error) {
	return &Task{Title: title}, nil
}

func (t *Task) IsValid() bool {
	return t.Title != ""
}
`
	if err := os.WriteFile(filepath.Join(tmpDir, "service.go"), []byte(code), 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	chunks, err := embeddings.ExtractChunksFromDirectory(tmpDir)
	if err != nil {
		t.Fatalf("ExtractChunksFromDirectory failed: %v", err)
	}

	if len(chunks) != 4 {
		t.Fatalf("expected 4 chunks (Task, TaskRepository, CreateTask, IsValid), got %d", len(chunks))
	}

	foundCreate := false
	foundRepo := false
	for _, ch := range chunks {
		if ch.Name == "CreateTask" && ch.Type == embeddings.ChunkFunc {
			foundCreate = true
		}
		if ch.Name == "TaskRepository" && ch.Type == embeddings.ChunkInterface {
			foundRepo = true
		}
	}

	if !foundCreate || !foundRepo {
		t.Errorf("failed to extract expected symbols from AST")
	}
}

func TestVectorIndexWithMockServer(t *testing.T) {
	// 1. Mock OpenAI-compatible embeddings server
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		data := make([]map[string]interface{}, len(req.Input))
		for i, text := range req.Input {
			// Mock vector representation
			var vec []float32
			if text == "query jwt auth" || text == "// ParseToken\nfunc ParseToken(t string) error" {
				vec = []float32{1.0, 0.0, 0.0}
			} else {
				vec = []float32{0.0, 1.0, 0.0}
			}
			data[i] = map[string]interface{}{
				"index":     i,
				"embedding": vec,
			}
		}

		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data": data,
		})
	}))
	defer mockServer.Close()

	client := embeddings.NewClient(mockServer.URL, "embeddings")
	idx := embeddings.NewIndex(client)

	chunks := CodeChunkCandidate()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := idx.BuildIndexes(ctx, chunks); err != nil {
		t.Fatalf("BuildIndexes failed: %v", err)
	}

	results := idx.Search(ctx, "query jwt auth", 2)
	if len(results) == 0 {
		t.Fatalf("expected search results")
	}

	if results[0].Chunk.Name != "ParseToken" {
		t.Errorf("expected top result to be ParseToken, got %s (similarity: %f)",
			results[0].Chunk.Name, results[0].Similarity)
	}
}

func TestIndexLexicalFallback(t *testing.T) {
	// No client -> should fallback to BM25
	idx := embeddings.NewIndex(nil)
	chunks := CodeChunkCandidate()

	ctx := context.Background()
	_ = idx.BuildIndexes(ctx, chunks)

	results := idx.Search(ctx, "sqlite3 connect database", 2)
	if len(results) == 0 {
		t.Fatalf("expected lexical fallback results")
	}

	if results[0].Chunk.Name != "OpenDB" {
		t.Errorf("expected top result to be OpenDB, got %s", results[0].Chunk.Name)
	}
}

func CodeChunkCandidate() []embeddings.CodeChunk {
	return []embeddings.CodeChunk{
		{
			ID:        "auth.go:10:ParseToken",
			Type:      embeddings.ChunkFunc,
			Name:      "ParseToken",
			Signature: "func ParseToken(t string) error",
			Doc:       "ParseToken validates JWT tokens",
			FullText:  "// ParseToken\nfunc ParseToken(t string) error",
		},
		{
			ID:        "db.go:25:OpenDB",
			Type:      embeddings.ChunkFunc,
			Name:      "OpenDB",
			Signature: "func OpenDB(path string) (*sql.DB, error)",
			Doc:       "OpenDB opens a local SQLite3 connection",
			FullText:  "// OpenDB opens a local SQLite3 connection\nfunc OpenDB(path string) (*sql.DB, error)",
		},
	}
}
