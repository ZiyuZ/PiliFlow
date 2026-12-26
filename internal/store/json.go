package store

import (
	"encoding/json"
	"errors"
	"io"
	"os"
)

func loadJSON[T any](path string) (T, error) {
	var zero, value T
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return zero, nil
	}
	if err != nil {
		return zero, err
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return zero, err
	}
	return value, nil
}

func saveJSON(path string, value any) error {
	return writeAtomic(path, func(w io.Writer) error { return json.NewEncoder(w).Encode(value) })
}

// Only public ratings keyed by Bilibili season ID belong in this file.
func LoadBangumiScores(path string) (map[string]float64, error) {
	return loadJSON[map[string]float64](path)
}

func SaveBangumiScores(path string, scores map[string]float64) error {
	return saveJSON(path, scores)
}
