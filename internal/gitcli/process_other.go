//go:build !unix

package gitcli

import "os/exec"

// The first CLI is supported on Unix. The entry point rejects other platforms
// before starting a run; this definition keeps cross compilation possible.
func configureProcess(cmd *exec.Cmd) {}
