package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	copilot "github.com/github/copilot-sdk/go"
)

const (
	// modelsCacheFile is the name of the JSON file stored inside .cauldocs/.
	modelsCacheFile = "models-cache.json"
	// modelsCacheTTL is how long the cached model list is considered fresh.
	modelsCacheTTL = 24 * time.Hour
)

// cachedModelEntry is the JSON-serialisable representation of a single model.
// It mirrors the fields of copilot.ModelInfo that are needed for model selection.
type cachedModelEntry struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	PolicyState       string  `json:"policy_state,omitempty"`
	BillingMultiplier float64 `json:"billing_multiplier,omitempty"`
	HasBilling        bool    `json:"has_billing"`
}

// modelsCache is the root structure written to models-cache.json.
type modelsCache struct {
	FetchedAt time.Time          `json:"fetched_at"`
	Models    []cachedModelEntry `json:"models"`
}

// toCachedEntry converts a copilot.ModelInfo into a cachedModelEntry.
func toCachedEntry(m copilot.ModelInfo) cachedModelEntry {
	e := cachedModelEntry{
		ID:   m.ID,
		Name: m.Name,
	}
	if m.Policy != nil {
		e.PolicyState = m.Policy.State
	}
	if m.Billing != nil {
		e.HasBilling = true
		e.BillingMultiplier = m.Billing.Multiplier
	}
	return e
}

// loadModelsCache reads the models cache from cauldocsDir.
// Returns nil (no error) when the cache is missing or expired.
func loadModelsCache(cauldocsDir string) ([]cachedModelEntry, error) {
	path := filepath.Join(cauldocsDir, modelsCacheFile)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil // cache miss — not an error
	}
	if err != nil {
		return nil, fmt.Errorf("reading models cache: %w", err)
	}

	var cache modelsCache
	if err := json.Unmarshal(data, &cache); err != nil {
		// Corrupted cache: treat as miss.
		return nil, nil //nolint:nilerr
	}

	if time.Since(cache.FetchedAt) > modelsCacheTTL {
		return nil, nil // expired
	}

	return cache.Models, nil
}

// saveModelsCache writes a fresh models list to cauldocsDir.
// Errors are non-fatal: the cache is best-effort.
func saveModelsCache(cauldocsDir string, models []copilot.ModelInfo) error {
	entries := make([]cachedModelEntry, len(models))
	for i, m := range models {
		entries[i] = toCachedEntry(m)
	}

	cache := modelsCache{
		FetchedAt: time.Now(),
		Models:    entries,
	}
	data, err := json.MarshalIndent(cache, "", "  ")
	if err != nil {
		return fmt.Errorf("marshalling models cache: %w", err)
	}

	path := filepath.Join(cauldocsDir, modelsCacheFile)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing models cache: %w", err)
	}
	return nil
}
