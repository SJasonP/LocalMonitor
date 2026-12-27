package codex

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type QueueRunner func(ctx context.Context, threadID, message, cwd string) (string, error)

type Scheduler struct {
	store     *Store
	codexHome string
	runner    QueueRunner

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

func DefaultQueueRunner(ctx context.Context, threadID, message, cwd string) (string, error) {
	bin := FindCodexBinary()
	if bin == "" {
		return "", fmt.Errorf("未找到 codex 可执行文件，请确认已安装 codex-cli")
	}
	args := []string{"queue", "--thread", threadID, "--message", message, "--resume"}
	if strings.TrimSpace(cwd) != "" {
		args = append(args, "--cd", cwd)
	}
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, bin, args...)
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if len(trimmed) > 500 {
		trimmed = trimmed[:500]
	}
	return trimmed, err
}

func NewScheduler(store *Store, codexHome string, runner QueueRunner) *Scheduler {
	if codexHome == "" {
		codexHome = CodexHomeDir()
	}
	if runner == nil {
		runner = DefaultQueueRunner
	}
	return &Scheduler{
		store:     store,
		codexHome: codexHome,
		runner:    runner,
	}
}

func (s *Scheduler) Start(parentCtx context.Context) {
	ctx, cancel := context.WithCancel(parentCtx)
	s.cancel = cancel
	s.done = make(chan struct{})

	go func() {
		defer close(s.done)
		log.Println("codex auto-resume scheduler started")
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		for {
			s.Tick(ctx, time.Now())
			select {
			case <-ctx.Done():
				log.Println("codex auto-resume scheduler stopped")
				return
			case <-ticker.C:
			}
		}
	}()
}

func (s *Scheduler) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.done != nil {
		<-s.done
	}
}

func pickResetTimestamp(rl *RateLimitsSnapshot) int64 {
	if rl == nil {
		return 0
	}
	// If weekly limit is hit (>=99%) while primary 5h is not exhausted, wait for weekly reset.
	if rl.Secondary != nil && rl.Secondary.UsedPercent >= 99 && (rl.Primary == nil || rl.Primary.UsedPercent < 95) {
		return rl.Secondary.ResetsAt
	}
	if rl.Primary != nil && rl.Primary.ResetsAt > 0 {
		return rl.Primary.ResetsAt
	}
	if rl.Secondary != nil && rl.Secondary.ResetsAt > 0 {
		return rl.Secondary.ResetsAt
	}
	return 0
}

func (s *Scheduler) Tick(ctx context.Context, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tasks, err := s.store.ListTasks()
	if err != nil {
		return
	}

	for _, t := range tasks {
		switch t.Mode {
		case "manual":
			if t.Status != "scheduled" || t.ScheduledAt == "" {
				continue
			}
			target, err := time.Parse(time.RFC3339, t.ScheduledAt)
			if err != nil {
				continue
			}
			if !now.Before(target) {
				s.executeTaskLocked(ctx, t, now)
			}

		case "smart":
			if t.Status != "watching" && t.Status != "scheduled" {
				continue
			}
			s.processSmartTaskLocked(ctx, t, now)
		}
	}
}

func (s *Scheduler) processSmartTaskLocked(ctx context.Context, t Task, now time.Time) {
	sess, _ := FindSessionByID(s.codexHome, t.ThreadID)
	if sess == nil {
		return
	}
	if t.ThreadTitle == "" && sess.Title != "" {
		t.ThreadTitle = sess.Title
	}
	if t.ThreadCwd == "" && sess.Cwd != "" {
		t.ThreadCwd = sess.Cwd
	}

	bufSec := t.BufferSec
	if bufSec < 0 {
		bufSec = 60
	}

	// Detect a new usage-limit stoppage on this thread.
	if sess.HitUsageLimit && sess.LastEventAt != "" && sess.LastEventAt != t.LastDetectedLimitAt {
		resetUnix := pickResetTimestamp(sess.RateLimits)
		var target time.Time
		if resetUnix > 0 {
			resetTime := time.Unix(resetUnix, 0)
			if resetTime.After(now) {
				target = resetTime.Add(time.Duration(bufSec) * time.Second)
			} else {
				target = now.Add(time.Duration(bufSec) * time.Second)
			}
		} else {
			// Fail-closed: if we cannot read resets_at, note it and wait without blind-firing.
			t.LastStatusNote = "检测到限额停止，但未能解析 resets_at 时间戳（等待下次更新或改用手动定时）"
			_ = s.store.UpdateTask(t)
			return
		}
		t.Status = "scheduled"
		t.ScheduledAt = target.Format(time.RFC3339)
		t.LastDetectedLimitAt = sess.LastEventAt
		t.LastStatusNote = fmt.Sprintf("检测到限额触发，已排程于 %s 自动续跑", target.Format("01-02 15:04:05"))
		_ = s.store.UpdateTask(t)
		return
	}

	if t.Status != "scheduled" || t.ScheduledAt == "" {
		return
	}
	target, err := time.Parse(time.RFC3339, t.ScheduledAt)
	if err != nil || now.Before(target) {
		return
	}

	// Fail-closed re-check right before firing: if user already manually resumed this thread, skip sending.
	if !sess.HitUsageLimit && sess.LastEventAt != "" && sess.LastEventAt != t.LastDetectedLimitAt {
		t.ScheduledAt = ""
		if t.AutoRewatch {
			t.Status = "watching"
			t.LastStatusNote = "检测到该会话已人工恢复新回合，跳过重复发送，继续监听"
		} else {
			t.Status = "cancelled"
			t.LastStatusNote = "检测到该会话已人工恢复新回合，已自动跳过"
		}
		_ = s.store.UpdateTask(t)
		return
	}

	s.executeTaskLocked(ctx, t, now)
}

// RunTaskNow executes a task immediately on explicit user request.
func (s *Scheduler) RunTaskNow(ctx context.Context, taskID string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, err := s.store.GetTask(taskID)
	if err != nil || t == nil {
		return nil, fmt.Errorf("未找到任务: %s", taskID)
	}
	updated := s.executeTaskLocked(ctx, *t, time.Now())
	return &updated, nil
}

func (s *Scheduler) executeTaskLocked(ctx context.Context, t Task, now time.Time) Task {
	t.Status = "running"
	_ = s.store.UpdateTask(t)

	out, err := s.runner(ctx, t.ThreadID, t.Message, t.ThreadCwd)
	execISO := now.Format(time.RFC3339)
	t.ExecutedAt = execISO

	histStatus := "sent"
	if err != nil {
		histStatus = "failed"
		t.Status = "failed"
		msg := err.Error()
		if out != "" {
			msg = out + " (" + msg + ")"
		}
		t.LastStatusNote = "续跑失败: " + msg
	} else {
		if t.Mode == "smart" && t.AutoRewatch {
			t.Status = "watching"
			t.ScheduledAt = ""
			t.LastStatusNote = fmt.Sprintf("已于 %s 发送续跑消息，继续监听下一轮限额", now.Format("01-02 15:04:05"))
		} else {
			t.Status = "sent"
			t.LastStatusNote = fmt.Sprintf("已于 %s 成功发送续跑消息", now.Format("01-02 15:04:05"))
		}
	}

	_ = s.store.UpdateTask(t)
	_ = s.store.AppendHistory(HistoryEntry{
		TaskID:      t.ID,
		ThreadID:    t.ThreadID,
		ThreadTitle: t.ThreadTitle,
		Mode:        t.Mode,
		Message:     t.Message,
		Status:      histStatus,
		Output:      out,
		ExecutedAt:  execISO,
	})
	return t
}
