package pkgs

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

//go:embed catalog.json
var embeddedCatalogData []byte

// CuratedCatalog holds curated Awesome-Go and Go standard library packages.
type CuratedCatalog struct {
	items []PackageInfo
	index *BM25Index
	once  sync.Once
}

var defaultCatalog *CuratedCatalog

func GetCuratedCatalog() *CuratedCatalog {
	if defaultCatalog == nil {
		defaultCatalog = &CuratedCatalog{}
		defaultCatalog.load()
	}
	return defaultCatalog
}

func (c *CuratedCatalog) load() {
	c.once.Do(func() {
		var list []PackageInfo
		if len(embeddedCatalogData) > 0 {
			_ = json.Unmarshal(embeddedCatalogData, &list)
		}
		c.items = list

		var docs [][]string
		for _, item := range list {
			docText := item.Name + " " + item.ImportPath + " " + item.Category + " " + item.Description
			docs = append(docs, Tokenize(docText))
		}
		c.index = NewBM25Index(docs)
	})
}

// Search queries the curated catalog using BM25 and fuzzy trigrams.
func (c *CuratedCatalog) Search(query string, limit int) []PackageInfo {
	c.load()
	if len(c.items) == 0 {
		return nil
	}

	qTokens := Tokenize(query)
	type hit struct {
		item  PackageInfo
		score float64
	}

	var hits []hit
	for i, item := range c.items {
		bm25Score := c.index.Score(i, qTokens)

		// Bonus for direct trigram fuzzy match on Name or Category
		fuzzyBonus := TrigramSimilarity(query, item.Name) * 3.0
		if strings.Contains(strings.ToLower(item.Category), strings.ToLower(query)) {
			fuzzyBonus += 2.0
		}

		finalScore := bm25Score + fuzzyBonus
		if finalScore > 0.1 {
			cpy := item
			cpy.Score = finalScore
			hits = append(hits, hit{item: cpy, score: finalScore})
		}
	}

	sort.Slice(hits, func(i, j int) bool {
		return hits[i].score > hits[j].score
	})

	var res []PackageInfo
	for i := 0; i < len(hits) && i < limit; i++ {
		res = append(res, hits[i].item)
	}
	return res
}

