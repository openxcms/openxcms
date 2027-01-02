package testenv

import (
	"os/signal"
	"syscall"
	"testing"
)

// FullDisk makes every write past size bytes of a file fail until the test
// ends, as a full disk does. It holds for the whole process, so the test
// must not run in parallel. Leave a few hundred kilobytes: the test program
// keeps a log of its own.
func FullDisk(t testing.TB, size uint64) {
	t.Helper()
	signal.Ignore(syscall.SIGXFSZ) // the write returns an error instead
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: size, Max: was.Max}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
			t.Error(err)
		}
	})
}
