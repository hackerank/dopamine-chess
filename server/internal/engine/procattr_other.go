//go:build !linux

package engine

import "os/exec"

// setProcAttr has nothing to set outside Linux (local tests on macOS).
func setProcAttr(*exec.Cmd) {}
