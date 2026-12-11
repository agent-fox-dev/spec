//go:build unix

package specrun

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// isolate starts the session in a process group of its own, so that ending it
// ends every process it started.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return endGroup(cmd) }
}

// isolateTree is isolate for a command whose own children start process
// groups of their own, as speca does for the tests of a package: ending it
// ends the command's group and the group of every process below it.
func isolateTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		groups := groupsBelow(cmd.Process.Pid)
		err := endGroup(cmd)
		for _, g := range groups {
			_ = syscall.Kill(-g, syscall.SIGKILL)
		}
		return err
	}
}

// groupsBelow are the process groups of the processes started below root,
// read from ps, without root's own group and the one specrun is in. None
// when ps cannot be run.
func groupsBelow(root int) []int {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,pgid=").Output()
	if err != nil {
		return nil
	}
	children, group := map[int][]int{}, map[int]int{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		pgid, err3 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		children[ppid], group[pid] = append(children[ppid], pid), pgid
	}
	var groups []int
	seen := map[int]bool{root: true, syscall.Getpgrp(): true, 0: true, 1: true}
	for queue := children[root]; len(queue) > 0; queue = queue[1:] {
		pid := queue[0]
		queue = append(queue, children[pid]...)
		if g := group[pid]; !seen[g] {
			seen[g] = true
			groups = append(groups, g)
		}
	}
	return groups
}

// detach starts a command in a process group of its own, so that an
// interrupt at the terminal reaches specrun and not the command.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// endGroup ends every process in the session's group.
func endGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
