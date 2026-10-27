package cli

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"syscall"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/service"
	"github.com/arnavprabhu/tally/agent/internal/state"
)

// daemonLockFile holds an exclusive flock (and the owner's pid) for the life of a daemon.
const daemonLockFile = "daemon.lock"

type daemonLock struct{ f *os.File }

func (l *daemonLock) release() {
	if l == nil || l.f == nil {
		return
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	_ = l.f.Close()
	l.f = nil
}

func tryDaemonLock(st *state.Store) (*daemonLock, error) {
	f, err := os.OpenFile(st.Path(daemonLockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	_ = f.Truncate(0)
	_, _ = f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return &daemonLock{f: f}, nil
}

func lockBusy(err error) bool {
	return errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN)
}

// acquireDaemonLock takes the single-daemon lock, waiting (and re-trying every 30s)
// while another daemon holds it. once=true fails fast instead.
func acquireDaemonLock(ctx context.Context, st *state.Store, logger *log.Logger, once bool) (*daemonLock, error) {
	noted := false
	for {
		l, err := tryDaemonLock(st)
		if err == nil {
			return l, nil
		}
		if !lockBusy(err) {
			return nil, fmt.Errorf("daemon lock: %w", err)
		}
		if once {
			return nil, fmt.Errorf("another tally daemon is running (pid %d)", daemonPID(st))
		}
		if !noted {
			logger.Printf("another tally daemon is running (pid %d); waiting for it to exit", daemonPID(st))
			noted = true
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(30 * time.Second):
		}
	}
}

// daemonPID is the pid of the daemon holding the lock (0 if none is running).
func daemonPID(st *state.Store) int { return service.RunningDaemonPID(st.Dir) }

// restartSelf replaces this process with the (just updated) binary at the same path,
// keeping the pid, so launchd/systemd/cron-started daemons all continue seamlessly.
// It only returns if exec fails; the caller then exits and the service manager
// (KeepAlive / Restart=always) starts the new binary.
func restartSelf(logger *log.Logger) {
	exe, err := executable()
	if err == nil {
		logger.Printf("restarting into %s", exe)
		err = syscall.Exec(exe, os.Args, os.Environ())
	}
	logger.Printf("restart failed (%v); exiting so the service manager restarts tally", err)
}
