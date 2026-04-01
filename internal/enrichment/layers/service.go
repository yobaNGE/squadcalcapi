package layers

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Layer struct {
	RawName   string `json:"rawName"`
	ShortName string `json:"shortName"`
}

type Service struct {
	dir string
}

func New(dir string) *Service {
	return &Service{dir: dir}
}

func (s *Service) Enrich(mapName string, payload []byte) ([]byte, error) {
	var base []Layer
	if err := json.Unmarshal(payload, &base); err != nil {
		return nil, fmt.Errorf("decode base layers payload: %w", err)
	}

	overrides, err := s.loadOverrides(mapName)
	if err != nil {
		return nil, err
	}

	if len(overrides) == 0 {
		return payload, nil
	}

	indexByRawName := make(map[string]int, len(base))
	for idx, layer := range base {
		indexByRawName[layer.RawName] = idx
	}

	for _, override := range overrides {
		if existingIdx, ok := indexByRawName[override.RawName]; ok {
			base[existingIdx] = override
			continue
		}
		base = append(base, override)
	}

	data, err := json.Marshal(base)
	if err != nil {
		return nil, fmt.Errorf("encode enriched layers payload: %w", err)
	}
	return data, nil
}

func (s *Service) loadOverrides(mapName string) ([]Layer, error) {
	path := filepath.Join(s.dir, mapName+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read layer overrides: %w", err)
	}

	var overrides []Layer
	if err := json.Unmarshal(data, &overrides); err != nil {
		return nil, fmt.Errorf("decode layer overrides: %w", err)
	}
	return overrides, nil
}
