package engine

import (
	"os/exec"
	"syscall"
)

// setProcAttr makes Linux kill the engine if the server dies, so no orphaned
// engine keeps burning CPU after a crash or a redeploy.
func setProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
