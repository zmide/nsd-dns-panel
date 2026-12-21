package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/zmide/nsd-dns-panel/pkg/dnskernel"
	"github.com/zmide/nsd-dns-panel/pkg/hooks"
)

func init() {
	dnskernel.RegisterModule(&WebhookHook{})
}

type WebhookHook struct {
	URL    string   `json:"url"`
	Secret string   `json:"secret,omitempty"`
	Events []string `json:"events,omitempty"`
	client *http.Client
}

func (*WebhookHook) ModuleInfo() dnskernel.ModuleInfo {
	return dnskernel.ModuleInfo{ID: "hooks.webhook", New: func() dnskernel.Module { return new(WebhookHook) }}
}

func (w *WebhookHook) Provision(ctx dnskernel.Context) error {
	r := ctx.Replacer()
	w.URL = strings.TrimSpace(r.ReplaceAll(w.URL))
	w.Secret = strings.TrimSpace(r.ReplaceAll(w.Secret))
	w.client = &http.Client{Timeout: 5 * time.Second}
	return nil
}

func (w *WebhookHook) Validate() error {
	if w.URL == "" {
		return errors.New("hooks.webhook requires url")
	}
	return nil
}

func (w *WebhookHook) OnEvent(ctx context.Context, ev hooks.Event) error {
	if len(w.Events) > 0 && !slices.Contains(w.Events, ev.Name) {
		return nil
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if w.Secret != "" {
		mac := hmac.New(sha256.New, []byte(w.Secret))
		mac.Write(body)
		req.Header.Set("X-NSD-DNS-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}
