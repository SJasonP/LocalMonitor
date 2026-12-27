package codex

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
	"github.com/google/uuid"
)

func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/codex/overview", m.handleOverview)
	mux.HandleFunc("GET /api/codex/sessions", m.handleSessions)
	mux.HandleFunc("GET /api/codex/tasks", m.handleListTasks)
	mux.HandleFunc("POST /api/codex/tasks", m.handleCreateTask)
	mux.HandleFunc("POST /api/codex/tasks/{id}/cancel", m.handleCancelTask)
	mux.HandleFunc("POST /api/codex/tasks/{id}/run", m.handleRunTask)
	mux.HandleFunc("DELETE /api/codex/tasks/{id}", m.handleDeleteTask)
}

func (m *Module) handleOverview(w http.ResponseWriter, _ *http.Request) {
	sessions, _ := ListRecentSessions(m.codexHome, 15)
	tasks, _ := m.store.ListTasks()
	history, _ := m.store.ListHistory(20)

	var latestRL *RateLimitsSnapshot
	for _, s := range sessions {
		if s.RateLimits != nil {
			latestRL = s.RateLimits
			break
		}
	}

	activeCount := 0
	for _, t := range tasks {
		if t.Status == "watching" || t.Status == "scheduled" || t.Status == "running" {
			activeCount++
		}
	}

	bin := FindCodexBinary()
	core.WriteJSON(w, http.StatusOK, map[string]any{
		"codex_binary":   bin,
		"codex_ready":    bin != "",
		"codex_home":     m.codexHome,
		"rate_limits":    latestRL,
		"active_tasks":   activeCount,
		"total_tasks":    len(tasks),
		"recent_history": history,
	})
}

func (m *Module) handleSessions(w http.ResponseWriter, _ *http.Request) {
	sessions, err := ListRecentSessions(m.codexHome, 25)
	if err != nil {
		core.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, map[string]any{"items": sessions})
}

func (m *Module) handleListTasks(w http.ResponseWriter, _ *http.Request) {
	tasks, err := m.store.ListTasks()
	if err != nil {
		core.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, map[string]any{"items": tasks})
}

type createTaskReq struct {
	Mode        string `json:"mode"` // "smart" | "manual"
	ThreadID    string `json:"thread_id"`
	ThreadTitle string `json:"thread_title"`
	ThreadCwd   string `json:"thread_cwd"`
	Message     string `json:"message"`
	ScheduledAt string `json:"scheduled_at"` // RFC3339 for manual mode
	BufferSec   *int   `json:"buffer_sec"`
	AutoRewatch *bool  `json:"auto_rewatch"`
}

func (m *Module) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req createTaskReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		core.WriteError(w, http.StatusBadRequest, "无效的 JSON 请求体")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "smart" && mode != "manual" {
		core.WriteError(w, http.StatusBadRequest, "mode 必须为 smart 或 manual")
		return
	}
	threadID := strings.TrimSpace(req.ThreadID)
	if threadID == "" {
		core.WriteError(w, http.StatusBadRequest, "请选择或填写目标会话 Thread ID")
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = "继续"
	}

	// Enrich title & cwd from ~/.codex if not provided.
	title := strings.TrimSpace(req.ThreadTitle)
	cwd := strings.TrimSpace(req.ThreadCwd)
	if sess, _ := FindSessionByID(m.codexHome, threadID); sess != nil {
		if title == "" {
			title = sess.Title
		}
		if cwd == "" {
			cwd = sess.Cwd
		}
	}

	bufSec := 60
	if req.BufferSec != nil {
		bufSec = *req.BufferSec
		if bufSec < 0 || bufSec > 3600 {
			core.WriteError(w, http.StatusBadRequest, "buffer_sec 必须在 0 到 3600 秒之间")
			return
		}
	}
	autoRewatch := mode == "smart"
	if req.AutoRewatch != nil {
		autoRewatch = *req.AutoRewatch
	}

	task := Task{
		ID:          uuid.NewString(),
		Mode:        mode,
		ThreadID:    threadID,
		ThreadTitle: title,
		ThreadCwd:   cwd,
		Message:     msg,
		BufferSec:   bufSec,
		AutoRewatch: autoRewatch,
	}

	if mode == "manual" {
		ts := strings.TrimSpace(req.ScheduledAt)
		parsed, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			core.WriteError(w, http.StatusBadRequest, "手动定时模式需要有效的触发时间 (RFC3339)")
			return
		}
		task.ScheduledAt = parsed.Format(time.RFC3339)
		task.Status = "scheduled"
		task.LastStatusNote = "等待到达指定时间自动发送"
	} else {
		task.Status = "watching"
		task.LastStatusNote = "正在监听该会话的限额重置状态"
	}

	if err := m.store.CreateTask(task); err != nil {
		core.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Run an immediate smart check so if the session is already rate-limited, it schedules right away!
	if mode == "smart" {
		m.scheduler.Tick(r.Context(), time.Now())
		if refreshed, err := m.store.GetTask(task.ID); err == nil && refreshed != nil {
			task = *refreshed
		}
	}
	core.WriteJSON(w, http.StatusCreated, task)
}

func (m *Module) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, err := m.store.GetTask(id)
	if err != nil || t == nil {
		core.WriteError(w, http.StatusNotFound, "任务不存在")
		return
	}
	t.Status = "cancelled"
	t.LastStatusNote = "已手动取消"
	if err := m.store.UpdateTask(*t); err != nil {
		core.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, t)
}

func (m *Module) handleRunTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	updated, err := m.scheduler.RunTaskNow(r.Context(), id)
	if err != nil {
		core.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, updated)
}

func (m *Module) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := m.store.DeleteTask(id); err != nil {
		core.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	core.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
