// État de la passerelle en une ligne JSON.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/Solyzon/privacy-gateway/internal/access"
	"github.com/Solyzon/privacy-gateway/internal/audit"
	"github.com/Solyzon/privacy-gateway/internal/service"
)

const (
	statusLimit  = 1500 * time.Millisecond
	statusHealth = 500 * time.Millisecond
)

type statusReport struct {
	Version    string `json:"version"`
	Running    bool   `json:"running"`
	Healthy    bool   `json:"healthy"`
	URL        string `json:"url"`
	Claude     bool   `json:"claude"`
	Codex      *bool  `json:"codex"`
	ManagedBy  string `json:"managed_by"`
	AutoUpdate bool   `json:"auto_update"`
	State      string `json:"state"`
	Detail     string `json:"detail"`

	Update *service.Transition `json:"update,omitempty"`
}

func statusText(svc service.Service) {
	running, state := svc.Running()
	url, _ := service.BaseURL(svc.Settings())
	fmt.Printf("service   %s\nhealthz   %v\nréglage   ANTHROPIC_BASE_URL=%s\n", state, running && svc.Alive(2*time.Second), access.Redact(url))
}

func statusJSON(svc service.Service) error {
	ctx, cancel := context.WithTimeout(context.Background(), statusLimit)
	defer cancel()
	findings := auditFindings(ctx, svc, statusHealth)
	r := statusReport{Version: version, URL: svc.Base(), ManagedBy: svc.ManagedBy(), AutoUpdate: svc.AutoUpdate(), Update: svc.Transition()}
	r.State, r.Detail = audit.State(findings)
	for _, f := range findings {
		switch f.Check {
		case "service":
			r.Running = f.OK
		case "healthz":
			r.Healthy = f.OK
		case "settings":
			r.Claude = f.OK
		case "codex":
			r.Codex = &f.OK
		}
	}
	if _, err := os.Stat(svc.Binary()); os.IsNotExist(err) {
		r.State, r.Detail = "absent", "passerelle non installée"
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}
