package clash

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
)

func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	register := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, h)
	}
	// Primary API routes (also mirrored under /api/clash/* for multi-module clarity).
	for _, prefix := range []string{"/api", "/api/clash"} {
		register("GET "+prefix+"/health", m.handleHealth)
		register("GET "+prefix+"/overview", m.handleOverview)
		register("GET "+prefix+"/daily", m.handleDaily)
		register("GET "+prefix+"/hourly", m.handleHourly)
		register("GET "+prefix+"/apps", m.handleApps)
		register("GET "+prefix+"/domains", m.handleDomains)
		register("GET "+prefix+"/rules", m.handleRules)
		register("GET "+prefix+"/drilldown", m.handleDrilldown)
		register("GET "+prefix+"/connections", m.handleConnections)
		register("GET "+prefix+"/export.csv", m.handleExportCSV)
		register("GET "+prefix+"/settings", m.handleGetSettings)
		register("POST "+prefix+"/settings", m.handlePostSettings)
		register("POST "+prefix+"/storage/compact", m.handleCompactStorage)
	}
}

func qStr(r *http.Request, key, def string) string {
	if v := r.URL.Query().Get(key); v != "" {
		return v
	}
	return def
}

func qInt(r *http.Request, key string, def int) int {
	if v := r.URL.Query().Get(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func qBool(r *http.Request, key string) bool {
	v := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(key)))
	return v == "1" || v == "true" || v == "yes"
}

func (m *Module) handleHealth(w http.ResponseWriter, _ *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.analytics.GetHealth())
}

func (m *Module) handleOverview(w http.ResponseWriter, r *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.analytics.GetOverview(
		qStr(r, "range", "cycle"), qStr(r, "scope", "target"),
		qStr(r, "start", ""), qStr(r, "end", ""),
	))
}

func (m *Module) handleDaily(w http.ResponseWriter, r *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.analytics.GetDailySeries(
		qStr(r, "range", "cycle"), qStr(r, "scope", "target"),
		qStr(r, "start", ""), qStr(r, "end", ""),
	))
}

func (m *Module) handleHourly(w http.ResponseWriter, r *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.analytics.GetHourlySeries(
		qStr(r, "date", ""), qStr(r, "scope", "target"),
	))
}

func (m *Module) handleApps(w http.ResponseWriter, r *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.analytics.GetTopApps(
		qStr(r, "range", "cycle"), qStr(r, "scope", "target"),
		qInt(r, "limit", 20), qStr(r, "start", ""), qStr(r, "end", ""),
	))
}

func (m *Module) handleDomains(w http.ResponseWriter, r *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.analytics.GetTopDomains(
		qStr(r, "range", "cycle"), qStr(r, "scope", "target"),
		qInt(r, "limit", 30), qBool(r, "group_root"),
		qStr(r, "start", ""), qStr(r, "end", ""),
	))
}

func (m *Module) handleRules(w http.ResponseWriter, r *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.analytics.GetTopRules(
		qStr(r, "range", "cycle"), qStr(r, "scope", "target"),
		qInt(r, "limit", 20), qStr(r, "start", ""), qStr(r, "end", ""),
	))
}

func (m *Module) handleDrilldown(w http.ResponseWriter, r *http.Request) {
	kind := qStr(r, "kind", "")
	if kind == "" {
		core.WriteError(w, http.StatusBadRequest, "缺少 kind 参数")
		return
	}
	res, err := m.analytics.GetDrilldown(
		kind, qStr(r, "value", ""), qStr(r, "payload", ""),
		qStr(r, "range", "cycle"), qStr(r, "scope", "target"),
		qStr(r, "start", ""), qStr(r, "end", ""),
	)
	if err != nil {
		core.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, res)
}

func (m *Module) handleConnections(w http.ResponseWriter, r *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.analytics.GetConnections(
		qStr(r, "scope", "target"), qStr(r, "search", ""),
		qBool(r, "active_only"), qStr(r, "sort", "total"),
		qInt(r, "limit", 50), qInt(r, "offset", 0),
	))
}

func (m *Module) handleExportCSV(w http.ResponseWriter, r *http.Request) {
	filename, data, err := m.analytics.ExportCSV(
		qStr(r, "kind", "domains"), qStr(r, "range", "cycle"),
		qStr(r, "scope", "target"), qBool(r, "group_root"),
		qStr(r, "start", ""), qStr(r, "end", ""),
	)
	if err != nil {
		core.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (m *Module) settingsPayload(cfg core.Config) map[string]any {
	cycle := core.ComputeBillingCycle(time.Now(), cfg.BillingResetDay, 0)
	offset := m.store.GetCycleOffset(cycle.CycleID)
	offsetGB := math.Round((float64(offset.OffsetBytes)/core.BytesPerGB)*1000) / 1000
	return map[string]any{
		"ok":     true,
		"config": cfg,
		"cycle":  cycle,
		"storage": m.store.GetStorageStats(),
		"cycle_offset": map[string]any{
			"cycle_id":     offset.CycleID,
			"offset_bytes": offset.OffsetBytes,
			"offset_gb":    offsetGB,
			"note":         offset.Note,
			"updated_at":   offset.UpdatedAt,
		},
	}
}

func (m *Module) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	core.WriteJSON(w, http.StatusOK, m.settingsPayload(m.cfg.Load()))
}

func (m *Module) handlePostSettings(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var body map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		core.WriteError(w, http.StatusBadRequest, "无效的 JSON 请求体")
		return
	}
	updatedCfg, err := m.cfg.Update(body)
	if err != nil {
		core.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if rawOffset, ok := body["offset_gb"]; ok {
		offsetGB, okNum := rawOffset.(float64)
		if !okNum || offsetGB < 0 || offsetGB > 100000 {
			core.WriteError(w, http.StatusBadRequest, "已用修正值 (offset_gb) 必须 >= 0")
			return
		}
		cycle := core.ComputeBillingCycle(time.Now(), updatedCfg.BillingResetDay, 0)
		note := strings.TrimSpace(fmt.Sprint(body["offset_note"]))
		if body["offset_note"] == nil {
			note = ""
		}
		if _, err := m.store.SetCycleOffset(cycle.CycleID, int64(math.Round(offsetGB*core.BytesPerGB)), note); err != nil {
			core.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	core.WriteJSON(w, http.StatusOK, m.settingsPayload(updatedCfg))
}

func (m *Module) handleCompactStorage(w http.ResponseWriter, _ *http.Request) {
	cfg := m.cfg.Load()
	res, err := m.store.MaintainStorage(cfg.ConnectionRetentionDays, true)
	if err != nil {
		core.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"result":  res,
		"storage": m.store.GetStorageStats(),
	})
}
