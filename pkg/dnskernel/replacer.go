package dnskernel

import (
	"os"
	"strings"
)

// Replacer expands `{env.VAR}` and custom `{key}` placeholders in config strings.
type Replacer struct {
	values map[string]string
	lookup func(string) (string, bool)
}

// NewReplacer creates a Replacer backed by os.LookupEnv.
func NewReplacer() *Replacer {
	return &Replacer{
		values: make(map[string]string),
		lookup: os.LookupEnv,
	}
}

// DefaultReplacer returns a fresh default Replacer.
func DefaultReplacer() *Replacer {
	return NewReplacer()
}

// Set binds a static key for `{key}` substitution.
func (r *Replacer) Set(key, val string) {
	if r.values == nil {
		r.values = make(map[string]string)
	}
	r.values[key] = val
}

// ReplaceAll expands all `{...}` placeholders in s.
func (r *Replacer) ReplaceAll(s string) string {
	if r == nil || !strings.Contains(s, "{") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		open := strings.IndexByte(s[i:], '{')
		if open < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+open])
		start := i + open + 1
		closeRel := strings.IndexByte(s[start:], '}')
		if closeRel < 0 {
			b.WriteString(s[i+open:])
			break
		}
		key := s[start : start+closeRel]
		if val, ok := r.resolve(key); ok {
			b.WriteString(val)
		} else {
			b.WriteString(s[i+open : start+closeRel+1])
		}
		i = start + closeRel + 1
	}
	return b.String()
}

func (r *Replacer) resolve(key string) (string, bool) {
	if val, ok := r.values[key]; ok {
		return val, true
	}
	if envName, ok := strings.CutPrefix(key, "env."); ok && r.lookup != nil {
		if val, found := r.lookup(envName); found {
			return val, true
		}
		return "", true
	}
	return "", false
}
