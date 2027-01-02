package core

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultUpdateCheckInterval = 6 * time.Hour
	startupUpdateDelay         = 5 * time.Second
	gitFetchTimeout            = 15 * time.Second
	gitOpTimeout               = 30 * time.Second
	webBuildTimeout            = 3 * time.Minute
	goBuildTimeout             = 3 * time.Minute
)

type UpdateStatus struct {
	Enabled        bool   `json:"enabled"`
	DisabledByFlag bool   `json:"disabled_by_flag"`
	IsGitRepo      bool   `json:"is_git_repo"`
	Branch         string `json:"branch"`
	Upstream       string `json:"upstream"`
	CurrentCommit  string `json:"current_commit"`
	RemoteCommit   string `json:"remote_commit"`
	BehindCount    int    `json:"behind_count"`
	AheadCount     int    `json:"ahead_count"`
	Dirty          bool   `json:"dirty"`
	State          string `json:"state"`
	ReasonCode     string `json:"reason_code"`
	Message        string `json:"message"`
	LastCheckedAt  string `json:"last_checked_at"`
	LastUpdatedAt  string `json:"last_updated_at"`
	LastError      string `json:"last_error"`
}

type Updater struct {
	projectDir     string
	targetBin      string
	cfg            *ConfigStore
	disabledByFlag bool
	onRestart      func(exePath string)

	mu     sync.RWMutex
	runMu  sync.Mutex
	status UpdateStatus
}

func resolveTargetBinary(projectDir string) string {
	fallback := filepath.Join(projectDir, "bin", "localmonitor"+platformExeExt())
	exe, err := os.Executable()
	if err != nil {
		return fallback
	}
	if realExe, err := filepath.EvalSymlinks(exe); err == nil {
		exe = realExe
	}
	absProj := projectDir
	if realProj, err := filepath.EvalSymlinks(projectDir); err == nil {
		absProj = realProj
	}
	rel, err := filepath.Rel(absProj, exe)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return exe
	}
	return fallback
}

func NewUpdater(projectDir string, cfg *ConfigStore, disabledByFlag bool, onRestart func(exePath string)) *Updater {
	return &Updater{
		projectDir:     projectDir,
		targetBin:      resolveTargetBinary(projectDir),
		cfg:            cfg,
		disabledByFlag: disabledByFlag,
		onRestart:      onRestart,
		status: UpdateStatus{
			DisabledByFlag: disabledByFlag,
			State:          "idle",
		},
	}
}

func (u *Updater) SetTargetBinaryForTest(path string) {
	u.targetBin = path
}

func (u *Updater) buildToolEnv() []string {
	env := os.Environ()
	extras := extraToolDirs()
	pathIdx := -1
	hasNoPrompt := false
	for i, kv := range env {
		key, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(key, "PATH") {
			pathIdx = i
		} else if key == "GIT_TERMINAL_PROMPT" {
			env[i] = "GIT_TERMINAL_PROMPT=0"
			hasNoPrompt = true
		}
	}
	if !hasNoPrompt {
		env = append(env, "GIT_TERMINAL_PROMPT=0")
	}
	if len(extras) > 0 {
		if pathIdx >= 0 {
			key, val, _ := strings.Cut(env[pathIdx], "=")
			existing := filepath.SplitList(val)
			seen := make(map[string]bool, len(existing))
			for _, p := range existing {
				seen[p] = true
			}
			for _, dir := range extras {
				if !seen[dir] {
					existing = append(existing, dir)
					seen[dir] = true
				}
			}
			env[pathIdx] = key + "=" + strings.Join(existing, string(os.PathListSeparator))
		} else {
			env = append(env, "PATH="+strings.Join(extras, string(os.PathListSeparator)))
		}
	}
	return env
}

func (u *Updater) runCmd(parentCtx context.Context, timeout time.Duration, dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = u.buildToolEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		errText := strings.TrimSpace(stderr.String())
		if errText == "" {
			errText = strings.TrimSpace(stdout.String())
		}
		if errText == "" {
			errText = err.Error()
		}
		if len(errText) > 280 {
			errText = errText[:280] + "..."
		}
		return strings.TrimSpace(stdout.String()), fmt.Errorf("%s: %s", name, errText)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func (u *Updater) cleanupStaleBinaries() {
	_ = os.Remove(u.targetBin + ".old")
	_ = os.Remove(u.targetBin + ".new")
}

func (u *Updater) setStatus(fn func(s *UpdateStatus)) UpdateStatus {
	u.mu.Lock()
	defer u.mu.Unlock()
	fn(&u.status)
	cp := u.status
	cp.Enabled = u.cfg.Load().AutoUpdate && !u.disabledByFlag
	cp.DisabledByFlag = u.disabledByFlag
	return cp
}

func (u *Updater) Status() UpdateStatus {
	u.mu.RLock()
	cp := u.status
	u.mu.RUnlock()
	cp.Enabled = u.cfg.Load().AutoUpdate && !u.disabledByFlag
	cp.DisabledByFlag = u.disabledByFlag
	return cp
}

func (u *Updater) probeLocalRepo(ctx context.Context) {
	if _, err := os.Stat(filepath.Join(u.projectDir, ".git")); err != nil {
		u.setStatus(func(s *UpdateStatus) {
			s.IsGitRepo = false
			s.State = "skipped"
			s.ReasonCode = "not_git_repo"
			s.Message = "not a git repository"
		})
		return
	}
	if _, err := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "--version"); err != nil {
		u.setStatus(func(s *UpdateStatus) {
			s.IsGitRepo = true
			s.State = "skipped"
			s.ReasonCode = "git_missing"
			s.Message = err.Error()
		})
		return
	}
	branch, _ := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-parse", "--abbrev-ref", "HEAD")
	commit, _ := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-parse", "--short", "HEAD")
	upstream, _ := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	porcelain, _ := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "status", "--porcelain")

	u.setStatus(func(s *UpdateStatus) {
		s.IsGitRepo = true
		s.Branch = branch
		s.CurrentCommit = commit
		s.Upstream = upstream
		s.Dirty = porcelain != ""
	})
}

func (u *Updater) Start(ctx context.Context) {
	u.cleanupStaleBinaries()
	u.probeLocalRepo(ctx)

	go func() {
		timer := time.NewTimer(startupUpdateDelay)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if u.cfg.Load().AutoUpdate && !u.disabledByFlag {
				st := u.CheckAndApply(ctx, true)
				log.Printf("updater: startup check -> state=%s reason=%s commit=%s", st.State, st.ReasonCode, st.CurrentCommit)
			}
		}

		ticker := time.NewTicker(defaultUpdateCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if u.cfg.Load().AutoUpdate && !u.disabledByFlag {
					st := u.CheckAndApply(ctx, true)
					log.Printf("updater: periodic check -> state=%s reason=%s commit=%s", st.State, st.ReasonCode, st.CurrentCommit)
				}
			}
		}
	}()
}

func (u *Updater) CheckAndApply(ctx context.Context, apply bool) UpdateStatus {
	if !u.runMu.TryLock() {
		return u.Status()
	}
	defer u.runMu.Unlock()

	nowStr := time.Now().Format(time.RFC3339)
	u.setStatus(func(s *UpdateStatus) {
		s.State = "checking"
		s.ReasonCode = ""
		s.Message = ""
		s.LastCheckedAt = nowStr
		s.LastError = ""
	})

	if _, err := os.Stat(filepath.Join(u.projectDir, ".git")); err != nil {
		return u.setStatus(func(s *UpdateStatus) {
			s.IsGitRepo = false
			s.State = "skipped"
			s.ReasonCode = "not_git_repo"
			s.Message = "not a git repository"
		})
	}
	if _, err := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "--version"); err != nil {
		return u.setStatus(func(s *UpdateStatus) {
			s.IsGitRepo = true
			s.State = "skipped"
			s.ReasonCode = "git_missing"
			s.Message = err.Error()
		})
	}

	commit, err := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-parse", "--short", "HEAD")
	if err != nil {
		return u.setStatus(func(s *UpdateStatus) {
			s.IsGitRepo = true
			s.State = "error"
			s.ReasonCode = "fetch_failed"
			s.LastError = err.Error()
			s.Message = err.Error()
		})
	}
	branch, _ := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-parse", "--abbrev-ref", "HEAD")
	porcelain, _ := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "status", "--porcelain")
	dirty := porcelain != ""

	u.setStatus(func(s *UpdateStatus) {
		s.IsGitRepo = true
		s.Branch = branch
		s.CurrentCommit = commit
		s.Dirty = dirty
	})

	if branch == "HEAD" || branch == "" {
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "skipped"
			s.ReasonCode = "detached_head"
			s.Message = "detached HEAD"
		})
	}

	upstream, err := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil || upstream == "" {
		return u.setStatus(func(s *UpdateStatus) {
			s.Upstream = ""
			s.State = "skipped"
			s.ReasonCode = "no_upstream"
			s.Message = "no upstream configured"
		})
	}
	u.setStatus(func(s *UpdateStatus) { s.Upstream = upstream })

	if _, err := u.runCmd(ctx, gitFetchTimeout, u.projectDir, "git", "fetch", "--quiet", "--no-tags"); err != nil {
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "error"
			s.ReasonCode = "fetch_failed"
			s.LastError = err.Error()
			s.Message = err.Error()
		})
	}

	remoteCommit, _ := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-parse", "--short", "@{u}")
	countsStr, err := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-list", "--left-right", "--count", "HEAD...@{u}")
	if err != nil {
		return u.setStatus(func(s *UpdateStatus) {
			s.RemoteCommit = remoteCommit
			s.State = "error"
			s.ReasonCode = "fetch_failed"
			s.LastError = err.Error()
			s.Message = err.Error()
		})
	}

	ahead, behind := 0, 0
	fields := strings.Fields(countsStr)
	if len(fields) == 2 {
		ahead, _ = strconv.Atoi(fields[0])
		behind, _ = strconv.Atoi(fields[1])
	}

	u.setStatus(func(s *UpdateStatus) {
		s.RemoteCommit = remoteCommit
		s.AheadCount = ahead
		s.BehindCount = behind
	})

	if behind == 0 {
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "up_to_date"
			s.ReasonCode = "up_to_date"
			s.Message = "up to date"
		})
	}
	if ahead > 0 {
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "skipped"
			s.ReasonCode = "diverged"
			s.Message = fmt.Sprintf("local branch ahead by %d and behind by %d", ahead, behind)
		})
	}
	if dirty {
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "skipped"
			s.ReasonCode = "dirty_worktree"
			s.Message = "working tree has uncommitted changes"
		})
	}
	if !apply {
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "available"
			s.ReasonCode = "available"
			s.Message = fmt.Sprintf("%d new commit(s) available", behind)
		})
	}

	return u.applyFastForwardAndRebuild(ctx, remoteCommit)
}

func (u *Updater) applyFastForwardAndRebuild(ctx context.Context, remoteCommit string) UpdateStatus {
	u.setStatus(func(s *UpdateStatus) {
		s.State = "updating"
		s.ReasonCode = ""
		s.Message = "pulling and rebuilding"
	})

	oldFullHEAD, err := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "rev-parse", "HEAD")
	if err != nil {
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "error"
			s.ReasonCode = "build_failed"
			s.LastError = err.Error()
			s.Message = err.Error()
		})
	}

	if _, err := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "merge", "--ff-only", "@{u}"); err != nil {
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "error"
			s.ReasonCode = "build_failed"
			s.LastError = err.Error()
			s.Message = err.Error()
		})
	}

	diffOut, _ := u.runCmd(ctx, gitOpTimeout, u.projectDir, "git", "diff", "--name-only", oldFullHEAD+"..HEAD")
	webChanged := false
	webDepsChanged := false
	for _, line := range strings.Split(diffOut, "\n") {
		p := strings.TrimSpace(line)
		if strings.HasPrefix(p, "web/") {
			webChanged = true
			if p == "web/pnpm-lock.yaml" || p == "web/package.json" {
				webDepsChanged = true
			}
		}
	}

	rollback := func() {
		_, _ = u.runCmd(context.Background(), gitOpTimeout, u.projectDir, "git", "reset", "--hard", oldFullHEAD)
	}
	failBuild := func(err error) UpdateStatus {
		rollback()
		return u.setStatus(func(s *UpdateStatus) {
			s.State = "error"
			s.ReasonCode = "build_failed"
			s.LastError = err.Error()
			s.Message = err.Error()
		})
	}

	if webChanged {
		webDir := filepath.Join(u.projectDir, "web")
		if _, err := os.Stat(filepath.Join(webDir, "node_modules")); os.IsNotExist(err) || webDepsChanged {
			if _, err := u.runCmd(ctx, webBuildTimeout, webDir, "pnpm", "install", "--frozen-lockfile"); err != nil {
				return failBuild(err)
			}
		}
		if _, err := u.runCmd(ctx, webBuildTimeout, webDir, "pnpm", "build"); err != nil {
			return failBuild(err)
		}
	}

	if err := os.MkdirAll(filepath.Dir(u.targetBin), 0o755); err != nil {
		return failBuild(err)
	}
	tmpBin := u.targetBin + ".new"
	_ = os.Remove(tmpBin)

	buildArgs := append([]string{"build"}, platformBuildArgs()...)
	buildArgs = append(buildArgs, "-o", tmpBin, "./cmd/localmonitor")
	if _, err := u.runCmd(ctx, goBuildTimeout, u.projectDir, "go", buildArgs...); err != nil {
		_ = os.Remove(tmpBin)
		return failBuild(err)
	}

	if err := replaceBinary(tmpBin, u.targetBin); err != nil {
		_ = os.Remove(tmpBin)
		return failBuild(err)
	}

	updatedAt := time.Now().Format(time.RFC3339)
	finalStatus := u.setStatus(func(s *UpdateStatus) {
		s.State = "restarting"
		s.ReasonCode = "restarting"
		s.CurrentCommit = remoteCommit
		s.BehindCount = 0
		s.LastUpdatedAt = updatedAt
		s.LastError = ""
		s.Message = "updated and restarting"
	})

	if u.onRestart != nil {
		target := u.targetBin
		go func() {
			time.Sleep(500 * time.Millisecond)
			u.onRestart(target)
		}()
	}
	return finalStatus
}
