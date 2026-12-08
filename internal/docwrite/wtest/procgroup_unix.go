//go:build unix

package wtest

import (
	"os/exec"
	"syscall"
)

// ownGroup puts a validator or converter in a process group of its own and makes the context's cancel kill the whole
// group: `epubcheck` is often a wrapper script that starts java, and soffice starts soffice.bin, so killing the program
// alone at the timeout left the real work running with the output pipes held open.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
