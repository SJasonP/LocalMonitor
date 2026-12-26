package clash

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
	"gopkg.in/yaml.v3"
)

type Endpoint struct {
	Kind   string // "unix", "pipe", or "http"
	Target string
	Secret string
}

type vergeYAML struct {
	ExternalControllerUnix string `yaml:"external-controller-unix"`
	ExternalControllerPipe string `yaml:"external-controller-pipe"`
	ExternalController     string `yaml:"external-controller"`
	Secret                 string `yaml:"secret"`
}

func loadVergeConfigs() vergeYAML {
	dir := vergeConfigDir()
	if dir == "" {
		return vergeYAML{}
	}
	var merged vergeYAML
	for _, name := range []string{"config.yaml", "clash-verge.yaml"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var parsed vergeYAML
		if err := yaml.Unmarshal(raw, &parsed); err != nil {
			continue
		}
		if merged.ExternalControllerUnix == "" {
			merged.ExternalControllerUnix = strings.TrimSpace(parsed.ExternalControllerUnix)
		}
		if merged.ExternalControllerPipe == "" {
			merged.ExternalControllerPipe = strings.TrimSpace(parsed.ExternalControllerPipe)
		}
		if merged.ExternalController == "" {
			merged.ExternalController = strings.TrimSpace(parsed.ExternalController)
		}
		if merged.Secret == "" {
			merged.Secret = strings.TrimSpace(parsed.Secret)
		}
	}
	return merged
}

func CandidateEndpoints(cfg core.Config) []Endpoint {
	verge := loadVergeConfigs()
	fallbackSecret := strings.TrimSpace(cfg.MihomoSecret)
	if fallbackSecret == "" {
		fallbackSecret = verge.Secret
	}

	var list []Endpoint
	if u := strings.TrimSpace(cfg.MihomoUnixSocket); u != "" {
		kind := "unix"
		if strings.HasPrefix(u, `\\.\pipe\`) {
			kind = "pipe"
		}
		list = append(list, Endpoint{Kind: kind, Target: u, Secret: fallbackSecret})
	}
	if h := strings.TrimSpace(cfg.MihomoHTTPURL); h != "" {
		if !strings.HasPrefix(h, "http://") && !strings.HasPrefix(h, "https://") {
			h = "http://" + h
		}
		list = append(list, Endpoint{Kind: "http", Target: h, Secret: fallbackSecret})
	}

	list = append(list, platformDefaultEndpoints(fallbackSecret)...)

	if verge.ExternalControllerPipe != "" {
		list = append(list, Endpoint{Kind: "pipe", Target: verge.ExternalControllerPipe, Secret: verge.Secret})
	}
	if verge.ExternalControllerUnix != "" {
		list = append(list, Endpoint{Kind: "unix", Target: verge.ExternalControllerUnix, Secret: verge.Secret})
	}
	if verge.ExternalController != "" {
		raw := verge.ExternalController
		if strings.HasPrefix(raw, ":") {
			raw = "127.0.0.1" + raw
		}
		if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
			raw = "http://" + raw
		}
		list = append(list, Endpoint{Kind: "http", Target: raw, Secret: verge.Secret})
	}

	seen := make(map[string]struct{}, len(list))
	dedup := make([]Endpoint, 0, len(list))
	for _, ep := range list {
		k := ep.Kind + ":" + ep.Target
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			dedup = append(dedup, ep)
		}
	}
	return dedup
}

type MihomoClient struct {
	timeout  time.Duration
	endpoint *Endpoint
}

func NewMihomoClient(timeout time.Duration) *MihomoClient {
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	return &MihomoClient{timeout: timeout}
}

func (c *MihomoClient) EndpointLabel() string {
	if c.endpoint == nil {
		return ""
	}
	return c.endpoint.Kind + ":" + c.endpoint.Target
}

func (c *MihomoClient) ClearEndpoint() {
	c.endpoint = nil
}

func (c *MihomoClient) SocketIdentity() string {
	if c.endpoint == nil {
		return ""
	}
	if c.endpoint.Kind == "unix" || c.endpoint.Kind == "pipe" {
		return ipcSocketIdentity(c.endpoint.Kind, c.endpoint.Target)
	}
	return c.endpoint.Kind + ":" + c.endpoint.Target
}

func (c *MihomoClient) request(ctx context.Context, ep Endpoint, reqPath string) ([]byte, error) {
	var httpClient *http.Client
	var url string

	if ep.Kind == "unix" || ep.Kind == "pipe" {
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialIPC(ctx, ep.Target)
			},
			DisableKeepAlives: true,
		}
		httpClient = &http.Client{Transport: tr, Timeout: c.timeout}
		url = "http://localhost" + reqPath
	} else {
		httpClient = &http.Client{Timeout: c.timeout}
		url = strings.TrimRight(ep.Target, "/") + reqPath
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if ep.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+ep.Secret)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		msg := string(body)
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return body, nil
}

type VersionResp struct {
	Version string `json:"version"`
}

type RawMetadata struct {
	Network         string `json:"network"`
	Type            string `json:"type"`
	SourceIP        string `json:"sourceIP"`
	DestinationIP   string `json:"destinationIP"`
	DestinationPort string `json:"destinationPort"`
	Host            string `json:"host"`
	SniffHost       string `json:"sniffHost"`
	Process         string `json:"process"`
	ProcessPath     string `json:"processPath"`
}

type RawConnection struct {
	ID          string      `json:"id"`
	Metadata    RawMetadata `json:"metadata"`
	Upload      int64       `json:"upload"`
	Download    int64       `json:"download"`
	Start       string      `json:"start"`
	Chains      []string    `json:"chains"`
	Rule        string      `json:"rule"`
	RulePayload string      `json:"rulePayload"`
}

type ConnectionsResp struct {
	UploadTotal   *int64          `json:"uploadTotal"`
	DownloadTotal *int64          `json:"downloadTotal"`
	Connections   []RawConnection `json:"connections"`
}

func (c *MihomoClient) Discover(ctx context.Context, cfg core.Config) (VersionResp, error) {
	var errs []string
	for _, cand := range CandidateEndpoints(cfg) {
		body, err := c.request(ctx, cand, "/version")
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s:%s (%v)", cand.Kind, cand.Target, err))
			continue
		}
		var v VersionResp
		if err := json.Unmarshal(body, &v); err != nil {
			errs = append(errs, fmt.Sprintf("%s:%s (%v)", cand.Kind, cand.Target, err))
			continue
		}
		ep := cand
		c.endpoint = &ep
		return v, nil
	}
	c.endpoint = nil
	if len(errs) == 0 {
		return VersionResp{}, errors.New("未找到可用的 mihomo 控制接口")
	}
	if len(errs) > 3 {
		errs = errs[:3]
	}
	return VersionResp{}, errors.New(strings.Join(errs, "; "))
}

func (c *MihomoClient) get(ctx context.Context, cfg core.Config, reqPath string) ([]byte, error) {
	if c.endpoint == nil {
		if _, err := c.Discover(ctx, cfg); err != nil {
			return nil, err
		}
	}
	body, err := c.request(ctx, *c.endpoint, reqPath)
	if err != nil {
		c.endpoint = nil
		if _, derr := c.Discover(ctx, cfg); derr != nil {
			return nil, derr
		}
		return c.request(ctx, *c.endpoint, reqPath)
	}
	return body, nil
}

func (c *MihomoClient) GetVersion(ctx context.Context, cfg core.Config) (VersionResp, error) {
	body, err := c.get(ctx, cfg, "/version")
	if err != nil {
		return VersionResp{}, err
	}
	var v VersionResp
	err = json.Unmarshal(body, &v)
	return v, err
}

func (c *MihomoClient) GetConnections(ctx context.Context, cfg core.Config) (ConnectionsResp, error) {
	body, err := c.get(ctx, cfg, "/connections")
	if err != nil {
		return ConnectionsResp{}, err
	}
	var resp ConnectionsResp
	err = json.Unmarshal(body, &resp)
	return resp, err
}
