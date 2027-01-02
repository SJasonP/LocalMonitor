package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	fullArgs := append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", fullArgs...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed in %s: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func setupTestRepo(t *testing.T) (bareDir, workDir, pusherDir string) {
	t.Helper()
	root := t.TempDir()
	bareDir = filepath.Join(root, "origin.git")
	workDir = filepath.Join(root, "work")
	pusherDir = filepath.Join(root, "pusher")

	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, bareDir, "init", "--bare", "--initial-branch=main")
	runGit(t, root, "clone", bareDir, workDir)
	runGit(t, workDir, "checkout", "-B", "main")

	if err := os.MkdirAll(filepath.Join(workDir, "cmd", "localmonitor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "go.mod"), []byte("module example.com/testlm\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "cmd", "localmonitor", "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, workDir, "add", ".")
	runGit(t, workDir, "commit", "-m", "initial v1")
	runGit(t, workDir, "push", "-u", "origin", "main")

	runGit(t, root, "clone", bareDir, pusherDir)
	return bareDir, workDir, pusherDir
}

func pushRemoteUpdate(t *testing.T, pusherDir, mainContent, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(pusherDir, "cmd", "localmonitor", "main.go"), []byte(mainContent), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, pusherDir, "add", ".")
	runGit(t, pusherDir, "commit", "-m", msg)
	runGit(t, pusherDir, "push", "origin", "main")
}

func TestUpdaterNonGitDir(t *testing.T) {
	dir := t.TempDir()
	u := NewUpdater(dir, NewConfigStore(dir), false, nil)
	st := u.CheckAndApply(context.Background(), true)
	if st.State != "skipped" || st.ReasonCode != "not_git_repo" {
		t.Fatalf("expected skipped/not_git_repo, got state=%s reason=%s", st.State, st.ReasonCode)
	}
}

func TestUpdaterDirtyWorktreeSkipped(t *testing.T) {
	_, workDir, pusherDir := setupTestRepo(t)
	pushRemoteUpdate(t, pusherDir, "package main\nfunc main() { _ = 2 }\n", "v2")

	dirtyFile := filepath.Join(workDir, "notes.txt")
	if err := os.WriteFile(dirtyFile, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	u := NewUpdater(workDir, NewConfigStore(workDir), false, nil)
	st := u.CheckAndApply(context.Background(), true)
	if st.State != "skipped" || st.ReasonCode != "dirty_worktree" {
		t.Fatalf("expected skipped/dirty_worktree, got state=%s reason=%s msg=%s", st.State, st.ReasonCode, st.Message)
	}
	data, err := os.ReadFile(dirtyFile)
	if err != nil || string(data) != "keep me" {
		t.Fatalf("dirty file was altered: %q err=%v", string(data), err)
	}
}

func TestUpdaterDivergedSkipped(t *testing.T) {
	_, workDir, pusherDir := setupTestRepo(t)
	pushRemoteUpdate(t, pusherDir, "package main\nfunc main() { _ = 2 }\n", "remote v2")

	if err := os.WriteFile(filepath.Join(workDir, "local.txt"), []byte("local commit"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, workDir, "add", "local.txt")
	runGit(t, workDir, "commit", "-m", "local unpushed")

	u := NewUpdater(workDir, NewConfigStore(workDir), false, nil)
	st := u.CheckAndApply(context.Background(), true)
	if st.State != "skipped" || st.ReasonCode != "diverged" {
		t.Fatalf("expected skipped/diverged, got state=%s reason=%s msg=%s", st.State, st.ReasonCode, st.Message)
	}
}

func TestUpdaterFastForwardAndBuild(t *testing.T) {
	_, workDir, pusherDir := setupTestRepo(t)
	pushRemoteUpdate(t, pusherDir, "package main\nfunc main() { println(\"v2\") }\n", "remote v2")

	targetBin := filepath.Join(workDir, "bin", "localmonitor"+platformExeExt())
	restarted := make(chan string, 1)
	var called atomic.Bool
	u := NewUpdater(workDir, NewConfigStore(workDir), false, func(exe string) {
		called.Store(true)
		restarted <- exe
	})
	u.SetTargetBinaryForTest(targetBin)

	st := u.CheckAndApply(context.Background(), true)
	if st.State != "restarting" || st.ReasonCode != "restarting" {
		t.Fatalf("expected restarting, got state=%s reason=%s err=%s", st.State, st.ReasonCode, st.LastError)
	}
	if st.CurrentCommit != st.RemoteCommit || st.BehindCount != 0 {
		t.Fatalf("expected synced commits, current=%s remote=%s behind=%d", st.CurrentCommit, st.RemoteCommit, st.BehindCount)
	}
	if _, err := os.Stat(targetBin); err != nil {
		t.Fatalf("expected rebuilt binary at %s: %v", targetBin, err)
	}
	gotExe := <-restarted
	if !called.Load() || gotExe != targetBin {
		t.Fatalf("expected restart callback with %s, got %s", targetBin, gotExe)
	}
}
