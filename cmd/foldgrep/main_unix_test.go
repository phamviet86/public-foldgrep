//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestQuietDoesNotWait names inputs that never end after a file that matches.
func TestQuietDoesNotWait(t *testing.T) {
	root := tree(t, map[string]string{"first": "hit\n"})
	t.Chdir(root)
	if err := syscall.Mkfifo(filepath.Join(root, "later"), 0o644); err != nil {
		t.Skip(err)
	}
	stdin, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdin.Close()
	defer w.Close()
	for _, args := range [][]string{{"-q", "hit", "first", "later"}, {"-q", "hit", "first", "-"}, {"-q", "hit", "first", "later", "first", "-"}} {
		done := make(chan int, 1)
		go func() {
			var o, e bytes.Buffer
			done <- run(args, stdin, &o, &e)
		}()
		select {
		case status := <-done:
			if status != 0 {
				t.Errorf("%q: status %d", args, status)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q waits", args)
		}
	}
}

func TestNamedPipe(t *testing.T) {
	root := tree(t, map[string]string{"first": "hit\n"})
	pipe := filepath.Join(root, "later")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skip(err)
	}
	go os.WriteFile(pipe, []byte("a hit\n"), 0)
	out, errs, status := call(t, root, "", "hit", "later", "first")
	if out != "later:a hit\nfirst:hit\n" || errs != "" || status != 0 {
		t.Errorf("status %d, stdout %q, stderr %q", status, out, errs)
	}
}
