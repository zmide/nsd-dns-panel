package yamladapter

import (
	"encoding/json"
	"fmt"

	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"go.yaml.in/yaml/v3"
)

func init() {
	dnskernel.RegisterAdapter("yaml", Adapter{})
	dnskernel.RegisterAdapter("yml", Adapter{})
}

type Adapter struct{}

func (Adapter) Adapt(body []byte, _ map[string]any) ([]byte, []dnskernel.Warning, error) {
	var raw any
	if err := yaml.Unmarshal(body, &raw); err != nil {
		return nil, nil, fmt.Errorf("parse YAML config: %w", err)
	}
	if raw == nil {
		return []byte("{}"), nil, nil
	}
	out, err := json.Marshal(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("convert YAML to JSON: %w", err)
	}
	return out, nil, nil
}
