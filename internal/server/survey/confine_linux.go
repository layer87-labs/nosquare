package survey

import (
	"errors"
	"os"
	"syscall"
	"time"
)

const itself = "/proc/self/exe" // the running program, also when the file has been replaced by a newer one

// confine sets limits of the kernel for this process. RLIMIT_DATA counts writable private memory; RLIMIT_AS is of no
// use here, because the Go runtime reserves far more addresses than it ever fills.
func confine(memory int64, seconds int) error {
	set := func(resource int, value uint64) error {
		return syscall.Setrlimit(resource, &syscall.Rlimit{Cur: value, Max: value})
	}
	// should the container run out of memory all the same, the kernel ends this process and not the server
	_ = os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0)
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10) // the server answers first
	return errors.Join(
		set(syscall.RLIMIT_DATA, uint64(memory)),
		// a second net under the timeout of the server; several threads may use up time at once
		set(syscall.RLIMIT_CPU, uint64(4*seconds)),
		set(syscall.RLIMIT_CORE, 0),
		set(syscall.RLIMIT_FSIZE, 0),
		set(syscall.RLIMIT_NOFILE, 16),
	)
}

// Hide keeps other processes of the same user, above all those that compute, from reading environment and memory of this
// one. A program that is started afterwards is not hidden.
func Hide() error {
	const dumpable = 4 // PR_SET_DUMPABLE
	if _, _, code := syscall.RawSyscall(syscall.SYS_PRCTL, dumpable, 0, 0); code != 0 {
		return code
	}
	return nil
}

// worked is how much time the processors have spent on this process.
func worked() time.Duration {
	var used syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &used); err != nil {
		return 0
	}
	return time.Duration(used.Utime.Nano() + used.Stime.Nano())
}
