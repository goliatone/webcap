//go:build !unix

package llms

import "os/exec"

func configureCodexProcess(_ *exec.Cmd) {}
