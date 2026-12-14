package store

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"strings"
)

const catalogQueryLimit = 30

// QueryCatalog returns at most 30 ranked entries from the published snapshot.
func (s *Store) QueryCatalog(ctx context.Context, d *Device, query string) (int, []CatalogItem, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return s.CatalogRev(), nil, nil
	}
	access := s.catalogAccess(d)
	rev, items, scanItems := s.catalogSnapshot()

	// Catalog updates replace the item slice instead of mutating it, so this
	// query does not block catalog refresh while comparing names or walking roots.
	results := make([]rankedCatalogItem, 0, catalogQueryLimit)
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return rev, nil, err
		}
		if access.sees(item) {
			results = addCatalogMatch(results, item, query)
		}
	}
	for shareID, entries := range scanItems {
		if !access.seesShare(shareID) {
			continue
		}
		for _, item := range entries {
			if err := ctx.Err(); err != nil {
				return rev, nil, err
			}
			results = addCatalogMatch(results, item, query)
		}
	}
	if err := ctx.Err(); err != nil {
		return rev, nil, err
	}
	out := make([]CatalogItem, len(results))
	for i := range results {
		out[i] = results[i].item
	}
	return rev, out, nil
}

type rankedCatalogItem struct {
	item CatalogItem
	path string
	rank int
}

func addCatalogMatch(results []rankedCatalogItem, item CatalogItem, query string) []rankedCatalogItem {
	name, path := item.searchName, item.searchPath
	if path == "" {
		name, path = strings.ToLower(item.Name), strings.ToLower(catalogPath(item))
	}
	var rank int
	switch {
	case name == query:
		rank = 4
	case strings.HasPrefix(name, query):
		rank = 3
	case strings.Contains(name, query):
		rank = 2
	case strings.Contains(path, query):
		rank = 1
	default:
		return results
	}
	if len(results) == catalogQueryLimit && rank < results[len(results)-1].rank {
		return results
	}
	candidate := rankedCatalogItem{item: item, path: path, rank: rank}
	index := sort.Search(len(results), func(i int) bool {
		return compareCatalogMatches(candidate, results[i]) < 0
	})
	if index >= catalogQueryLimit {
		return results
	}
	if len(results) == catalogQueryLimit {
		copy(results[index+1:], results[index:])
		results[index] = candidate
		return results
	}
	return slices.Insert(results, index, candidate)
}

func compareCatalogMatches(a, b rankedCatalogItem) int {
	if rank := cmp.Compare(b.rank, a.rank); rank != 0 {
		return rank
	}
	if a.item.IsDir != b.item.IsDir {
		if a.item.IsDir {
			return -1
		}
		return 1
	}
	return cmp.Or(strings.Compare(a.path, b.path), strings.Compare(a.item.Name, b.item.Name), strings.Compare(a.item.FileID, b.item.FileID),
		strings.Compare(a.item.ProjectID, b.item.ProjectID), strings.Compare(a.item.ShareID, b.item.ShareID))
}

// prepareCatalogItems runs before publishing a snapshot, so a query only
// compares strings instead of normalizing the same names and paths repeatedly.
func prepareCatalogItems(items []CatalogItem) []CatalogItem {
	for i := range items {
		items[i].searchName = strings.ToLower(items[i].Name)
		items[i].searchPath = strings.ToLower(catalogPath(items[i]))
	}
	return items
}

func catalogPath(item CatalogItem) string {
	var parts []string
	switch {
	case item.Kind == "drive":
		parts = []string{"我的网盘", item.Rel, item.Name}
	case item.Kind == "scan":
		parts = []string{item.ShareName, item.Rel, item.Name}
	case item.ProjectRoot:
		parts = []string{item.ShareName, item.Type, item.Name}
	default:
		parts = []string{item.ShareName, item.Type, item.ProjectName, item.Category, item.Rel, item.Name}
	}
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " / ")
}
