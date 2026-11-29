package runner

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// A tool such as go run or a task shell can leave its child holding our
// stdout/stderr pipes after the launcher exits. Cancel the whole step group.
func configureProcessCancellation(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
