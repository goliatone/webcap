//go:build unix

package llms

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"
)

func configureCodexProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = sync.OnceValue(func() error {
		// A configured Codex command owns its process group. Cancel the group
		// even if the leader exited while a child was holding its pipes open.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	})
}
