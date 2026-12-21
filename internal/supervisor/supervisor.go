// Package supervisor prepares the data volume and runs basic-memory as an
// unprivileged child process.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/evaloote/basicmemory-railway-template/internal/config"
)

// secretKeys never reach the upstream process.
var secretKeys = map[string]bool{
	"AUTH_TOKEN": true,
	"PORT":       true, // would make the upstream think it owns the public port
}

// platformPrefix marks Railway-injected variables (project, service and
// environment ids, private domains, and similar). The upstream has no use for
// them, so they are withheld.
const platformPrefix = "RAILWAY_"

// defaults are applied only when the operator has not set the variable.
var defaults = map[string]string{
	"BASIC_MEMORY_DEFAULT_PROJECT": "main",
	"BASIC_MEMORY_SYNC_CHANGES":    "true",
	"BASIC_MEMORY_NO_PROMOS":       "1",
}

// Environ builds the child environment from parent. HOME is moved onto the
// volume because basic-memory keeps memory.db and config.json in
// $HOME/.basic-memory; without this they vanish on every redeploy.
func Environ(parent []string, cfg config.Config) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(parent)+len(defaults)+1)
	for _, kv := range parent {
		k, _, _ := strings.Cut(kv, "=")
		if secretKeys[k] || k == "HOME" || strings.HasPrefix(k, platformPrefix) {
			continue
		}
		seen[k] = true
		out = append(out, kv)
	}
	for k, v := range defaults {
		if !seen[k] {
			out = append(out, k+"="+v)
		}
	}
	return append(out, "HOME="+cfg.HomeDir)
}

// Prepare creates the volume layout and, when running as root, hands it to the
// unprivileged user. Railway mounts volumes root-owned, so this must run before
// the upstream starts.
func Prepare(cfg config.Config, log *slog.Logger) error {
	for _, d := range []string{cfg.DataDir, cfg.HomeDir, filepath.Join(cfg.DataDir, "basic-memory")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	if os.Geteuid() != 0 {
		log.Info("not root: skipping chown", "uid", os.Geteuid())
		return nil
	}
	// os.Root scopes every operation to DataDir, so a symlink planted inside
	// the volume cannot redirect a chown to a path outside it.
	root, err := os.OpenRoot(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("open %s: %w", cfg.DataDir, err)
	}
	defer func() { _ = root.Close() }()
	changed := 0
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) == cfg.UID && int(st.Gid) == cfg.GID {
			return nil
		}
		if err := root.Lchown(p, cfg.UID, cfg.GID); err != nil {
			return err
		}
		changed++
		return nil
	})
	if err != nil {
		return fmt.Errorf("chown %s: %w", cfg.DataDir, err)
	}
	log.Info("volume ready", "dir", cfg.DataDir, "chowned", changed)
	return nil
}

// Command builds the upstream process. It drops to cfg.UID/GID when root.
func Command(ctx context.Context, cfg config.Config, parentEnv []string) *exec.Cmd {
	//nolint:gosec // command is operator-configured via BM_COMMAND, not request input
	cmd := exec.CommandContext(ctx, cfg.UpstreamCommand, cfg.UpstreamArgs()...)
	cmd.Env = Environ(parentEnv, cfg)
	cmd.Dir = cfg.DataDir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 15 * time.Second // then SIGKILL
	cmd.SysProcAttr = &syscall.SysProcAttr{}
	if os.Geteuid() == 0 {
		// config.Load bounds UID/GID to 0..math.MaxInt32, so the conversion is safe.
		cmd.SysProcAttr.Credential = &syscall.Credential{Uid: uint32(cfg.UID), Gid: uint32(cfg.GID)} //nolint:gosec
	}
	return cmd
}

// Run starts the upstream and blocks until it exits. If ctx is cancelled the
// upstream receives SIGTERM and gets WaitDelay to drain. A context-driven stop
// is not an error.
func Run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	cmd := Command(ctx, cfg, os.Environ())
	log.Info("starting upstream", "cmd", cfg.UpstreamCommand, "args", cfg.UpstreamArgs(), "uid", cfg.UID)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start upstream: %w", err)
	}
	err := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return fmt.Errorf("upstream exited: %w", exit)
	}
	if err != nil {
		return err
	}
	return errors.New("upstream exited unexpectedly")
}
