package pkgs

import (
	"math"
	"regexp"
	"strings"
	"unicode"
)

var nonAlphaNumRegex = regexp.MustCompile(`[^a-zA-Z0-9_\-\.]+`)

// Tokenize normalizes text into lowercase tokens, splitting by non-alphanumeric runes and camelCase.
func Tokenize(text string) []string {
	var tokens []string
	clean := nonAlphaNumRegex.ReplaceAllString(text, " ")
	words := strings.Fields(clean)

	for _, w := range words {
		wLower := strings.ToLower(w)
		if len(wLower) > 1 {
			tokens = append(tokens, wLower)
		}

		// Also break camelCase if present
		var sub []rune
		for i, r := range w {
			if unicode.IsUpper(r) && i > 0 {
				if len(sub) > 1 {
					tokens = append(tokens, strings.ToLower(string(sub)))
				}
				sub = []rune{r}
			} else {
				sub = append(sub, r)
			}
		}
		if len(sub) > 1 {
			tokens = append(tokens, strings.ToLower(string(sub)))
		}
	}
	return dedupe(tokens)
}

func dedupe(slice []string) []string {
	seen := make(map[string]bool, len(slice))
	var res []string
	for _, s := range slice {
		if !seen[s] {
			seen[s] = true
			res = append(res, s)
		}
	}
	return res
}

// BM25Index implements Okapi BM25 ranking over a collection of documents.
type BM25Index struct {
	k1       float64
	b        float64
	docLens  []int
	avgDocLen float64
	docFreq  map[string]int
	numDocs  int
	docTerms [][]string
}

// NewBM25Index builds a BM25 index from a slice of document token lists.
func NewBM25Index(docs [][]string) *BM25Index {
	n := len(docs)
	idx := &BM25Index{
		k1:       1.5,
		b:        0.75,
		docLens:  make([]int, n),
		docFreq:  make(map[string]int),
		numDocs:  n,
		docTerms: docs,
	}

	totalLen := 0
	for i, doc := range docs {
		idx.docLens[i] = len(doc)
		totalLen += len(doc)
		seenInDoc := make(map[string]bool)
		for _, term := range doc {
			if !seenInDoc[term] {
				idx.docFreq[term]++
				seenInDoc[term] = true
			}
		}
	}

	if n > 0 {
		idx.avgDocLen = float64(totalLen) / float64(n)
	}
	return idx
}

// Score computes Okapi BM25 score for a specific document against query tokens.
func (idx *BM25Index) Score(docID int, queryTokens []string) float64 {
	if docID >= idx.numDocs || idx.numDocs == 0 {
		return 0.0
	}

	// Calculate term frequencies in the document
	tf := make(map[string]int)
	for _, term := range idx.docTerms[docID] {
		tf[term]++
	}

	docLen := float64(idx.docLens[docID])
	score := 0.0

	for _, q := range queryTokens {
		f := float64(tf[q])
		if f == 0 {
			continue
		}
		df := float64(idx.docFreq[q])
		idf := math.Log(1.0 + (float64(idx.numDocs)-df+0.5)/(df+0.5))
		if idf < 0 {
			idf = 0.01
		}

		num := f * (idx.k1 + 1.0)
		denom := f + idx.k1*(1.0-idx.b+idx.b*(docLen/idx.avgDocLen))
		score += idf * (num / denom)
	}

	return score
}

// TrigramSimilarity computes simple Character Trigram Jaccard similarity between two strings.
func TrigramSimilarity(a, b string) float64 {
	aNorm := strings.ToLower(strings.TrimSpace(a))
	bNorm := strings.ToLower(strings.TrimSpace(b))
	if aNorm == bNorm && aNorm != "" {
		return 1.0
	}
	if len(aNorm) < 3 || len(bNorm) < 3 {
		if strings.Contains(aNorm, bNorm) || strings.Contains(bNorm, aNorm) {
			return 0.8
		}
		return 0.0
	}

	triA := extractTrigrams(aNorm)
	triB := extractTrigrams(bNorm)

	intersection := 0
	for t := range triA {
		if triB[t] {
			intersection++
		}
	}

	union := len(triA) + len(triB) - intersection
	if union == 0 {
		return 0.0
	}
	return float64(intersection) / float64(union)
}

func extractTrigrams(s string) map[string]bool {
	res := make(map[string]bool)
	runes := []rune(s)
	for i := 0; i <= len(runes)-3; i++ {
		res[string(runes[i:i+3])] = true
	}
	return res
}

