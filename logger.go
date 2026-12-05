package main

import (
	"fmt"
	"os"
	"sync"
	"time"
)

// A tiny structured logger: every line goes to stderr and, when configured, to
// a file. Logging is cheap and lock-protected; call sites stay lightweight.
var (
	logMu   sync.Mutex
	logFile *os.File
)

func initLogging(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	logFile = f
	return nil
}

func logf(level, format string, args ...any) {
	line := fmt.Sprintf("%s [%s] %s", time.Now().Format("2006-01-02 15:04:05.000"), level, fmt.Sprintf(format, args...))
	logMu.Lock()
	fmt.Fprintln(os.Stderr, line)
	if logFile != nil {
		fmt.Fprintln(logFile, line)
	}
	logMu.Unlock()
}
