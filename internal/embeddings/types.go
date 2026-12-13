package embeddings

// ChunkType identifies the semantic nature of a code chunk.
type ChunkType string

const (
	ChunkFunc      ChunkType = "func"
	ChunkMethod    ChunkType = "method"
	ChunkInterface ChunkType = "interface"
	ChunkStruct    ChunkType = "struct"
	ChunkTypeDecl  ChunkType = "type"
	ChunkLivingDoc ChunkType = "living_doc"
	ChunkGlossary  ChunkType = "glossary"
	ChunkRepoMap   ChunkType = "repo_map"
)

// CodeChunk represents an extracted, self-contained semantic unit of Go code.
type CodeChunk struct {
	ID         string    `json:"id"`
	Type       ChunkType `json:"type"`
	Name       string    `json:"name"`
	Package    string    `json:"package"`
	File       string    `json:"file"`
	Line       int       `json:"line"`
	Signature  string    `json:"signature"`
	Doc        string    `json:"doc"`
	FullText   string    `json:"full_text"`
	Vector     []float32 `json:"vector,omitempty"`
}

// SearchMatch represents a scored result from semantic indexing.
type SearchMatch struct {
	Chunk      CodeChunk `json:"chunk"`
	Similarity float64   `json:"similarity"`
	Reason     string    `json:"reason,omitempty"`
}

