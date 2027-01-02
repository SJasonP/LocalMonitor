package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const BytesPerGB = 1024 * 1024 * 1024

// Config holds runtime settings merged from config.default.json and data/config.json.
type Config struct {
	Host                    string  `json:"host"`
	Port                    int     `json:"port"`
	TargetChain             string  `json:"target_chain"`
	MonthlyCapGB            float64 `json:"monthly_cap_gb"`
	MonthlyTargetGB         float64 `json:"monthly_target_gb"`
	BillingResetDay         int     `json:"billing_reset_day"`
	PollIntervalSec         float64 `json:"poll_interval_sec"`
	FlushIntervalSec        float64 `json:"flush_interval_sec"`
	ConnectionRetentionDays int     `json:"connection_retention_days"`
	AutoUpdate              bool    `json:"auto_update"`
	MihomoUnixSocket        string  `json:"mihomo_unix_socket"`
	MihomoHTTPURL           string  `json:"mihomo_http_url"`
	MihomoSecret            string  `json:"mihomo_secret"`
}

func DefaultConfig() Config {
	return Config{
		Host:                    "127.0.0.1",
		Port:                    19097,
		TargetChain:             "PROXY",
		MonthlyCapGB:            100.0,
		MonthlyTargetGB:         90.0,
		BillingResetDay:         1,
		PollIntervalSec:         1.0,
		FlushIntervalSec:        3.0,
		ConnectionRetentionDays: 3,
		AutoUpdate:              true,
	}
}

// ConfigStore manages atomic, thread-safe access to default + user JSON configs.
type ConfigStore struct {
	mu          sync.RWMutex
	defaultPath string
	userPath    string
}

func NewConfigStore(projectDir string) *ConfigStore {
	return &ConfigStore{
		defaultPath: filepath.Join(projectDir, "config.default.json"),
		userPath:    filepath.Join(projectDir, "data", "config.json"),
	}
}

func readJSONMap(path string) map[string]any {
	raw, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func (s *ConfigStore) Load() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()

	merged := map[string]any{}
	for k, v := range readJSONMap(s.defaultPath) {
		merged[k] = v
	}
	for k, v := range readJSONMap(s.userPath) {
		merged[k] = v
	}
	cfg := DefaultConfig()
	if b, err := json.Marshal(merged); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if !IsLoopbackHost(cfg.Host) {
		cfg.Host = "127.0.0.1"
	}
	if cfg.Port <= 0 {
		cfg.Port = 19097
	}
	if cfg.TargetChain == "" {
		cfg.TargetChain = "PROXY"
	}
	return cfg
}

func (s *ConfigStore) Update(updates map[string]any) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	clean := map[string]any{}
	for k, v := range updates {
		switch k {
		case "target_chain":
			val := strings.TrimSpace(fmt.Sprint(v))
			if val == "" {
				return Config{}, errors.New("target_chain 不能为空")
			}
			clean[k] = val
		case "monthly_cap_gb", "monthly_target_gb":
			num, ok := toFloat(v)
			if !ok || num <= 0 || num > 100000 {
				return Config{}, fmt.Errorf("%s 必须大于 0 且小于 100000", k)
			}
			clean[k] = math.Round(num*100) / 100
		case "billing_reset_day":
			num, ok := toFloat(v)
			day := int(num)
			if !ok || day < 1 || day > 31 {
				return Config{}, errors.New("billing_reset_day 必须在 1 到 31 之间")
			}
			clean[k] = day
		case "poll_interval_sec", "flush_interval_sec":
			num, ok := toFloat(v)
			if !ok || num < 0.5 || num > 60 {
				return Config{}, fmt.Errorf("%s 必须在 0.5 到 60 秒之间", k)
			}
			clean[k] = math.Round(num*100) / 100
		case "connection_retention_days":
			num, ok := toFloat(v)
			days := int(num)
			if !ok || days < 0 || days > 365 {
				return Config{}, errors.New("connection_retention_days 必须在 0 到 365 之间")
			}
			clean[k] = days
		case "auto_update":
			b, ok := v.(bool)
			if !ok {
				return Config{}, errors.New("auto_update 必须为布尔值")
			}
			clean[k] = b
		case "mihomo_unix_socket", "mihomo_http_url", "mihomo_secret":
			clean[k] = strings.TrimSpace(fmt.Sprint(v))
		}
	}

	defaults := readJSONMap(s.defaultPath)
	currentUser := readJSONMap(s.userPath)
	for k, v := range clean {
		currentUser[k] = v
	}

	merged := map[string]any{}
	for k, v := range defaults {
		merged[k] = v
	}
	for k, v := range currentUser {
		merged[k] = v
	}
	cfg := DefaultConfig()
	if b, err := json.Marshal(merged); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.MonthlyTargetGB > cfg.MonthlyCapGB {
		return Config{}, errors.New("安全目标流量 (monthly_target_gb) 不能大于总上限 (monthly_cap_gb)")
	}

	if err := os.MkdirAll(filepath.Dir(s.userPath), 0o755); err != nil {
		return Config{}, err
	}
	encoded, err := json.MarshalIndent(currentUser, "", "  ")
	if err != nil {
		return Config{}, err
	}
	encoded = append(encoded, '\n')
	tmpPath := s.userPath + ".tmp"
	if err := os.WriteFile(tmpPath, encoded, 0o644); err != nil {
		return Config{}, err
	}
	if err := os.Rename(tmpPath, s.userPath); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

// BillingCycle represents a monthly billing cycle bounded by [start_date, end_date].
type BillingCycle struct {
	CycleID       string `json:"cycle_id"`
	StartDate     string `json:"start_date"`
	EndDate       string `json:"end_date"`
	NextResetDate string `json:"next_reset_date"`
	StartISO      string `json:"start_iso"`
	EndISO        string `json:"end_iso"`
	TotalDays     int    `json:"total_days"`
	ElapsedDays   int    `json:"elapsed_days"`
	DaysRemaining int    `json:"days_remaining"`
	ResetDay      int    `json:"reset_day"`
}

func shiftMonth(year, month, delta int) (int, int) {
	total := (year*12 + (month - 1)) + delta
	return total / 12, (total % 12) + 1
}

func daysInMonth(year, month int) int {
	return time.Date(year, time.Month(month+1), 0, 0, 0, 0, 0, time.UTC).Day()
}

func resetTimeForMonth(year, month, resetDay int, loc *time.Location) time.Time {
	lastDay := daysInMonth(year, month)
	day := resetDay
	if day < 1 {
		day = 1
	}
	if day > lastDay {
		day = lastDay
	}
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, loc)
}

func ComputeBillingCycle(now time.Time, resetDay, offsetCycles int) BillingCycle {
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	curReset := resetTimeForMonth(now.Year(), int(now.Month()), resetDay, loc)
	baseYear, baseMonth := now.Year(), int(now.Month())
	if now.Before(curReset) {
		baseYear, baseMonth = shiftMonth(baseYear, baseMonth, -1)
	}

	startYear, startMonth := shiftMonth(baseYear, baseMonth, offsetCycles)
	endYear, endMonth := shiftMonth(startYear, startMonth, 1)

	startDT := resetTimeForMonth(startYear, startMonth, resetDay, loc)
	endDT := resetTimeForMonth(endYear, endMonth, resetDay, loc)

	totalDays := int(endDT.Sub(startDT).Hours() / 24)
	if totalDays < 1 {
		totalDays = 1
	}

	nowDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	var elapsedDays, daysRemaining int
	switch {
	case offsetCycles == 0:
		elapsedDays = int(nowDay.Sub(startDT).Hours()/24) + 1
		if elapsedDays < 1 {
			elapsedDays = 1
		}
		if elapsedDays > totalDays {
			elapsedDays = totalDays
		}
		daysRemaining = int(endDT.Sub(nowDay).Hours() / 24)
		if daysRemaining < 0 {
			daysRemaining = 0
		}
	case offsetCycles < 0:
		elapsedDays = totalDays
		daysRemaining = 0
	default:
		elapsedDays = 0
		daysRemaining = totalDays
	}

	endInclusive := endDT.AddDate(0, 0, -1)
	return BillingCycle{
		CycleID:       startDT.Format("2006-01-02"),
		StartDate:     startDT.Format("2006-01-02"),
		EndDate:       endInclusive.Format("2006-01-02"),
		NextResetDate: endDT.Format("2006-01-02"),
		StartISO:      startDT.Format(time.RFC3339),
		EndISO:        endDT.Format(time.RFC3339),
		TotalDays:     totalDays,
		ElapsedDays:   elapsedDays,
		DaysRemaining: daysRemaining,
		ResetDay:      resetDay,
	}
}
