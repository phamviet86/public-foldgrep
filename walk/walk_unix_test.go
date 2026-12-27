//go:build unix

package walk

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestNamedPipes(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"a.txt": ""})
	for _, name := range []string{".gitignore", "pipe"} {
		if err := syscall.Mkfifo(filepath.Join(root, name), 0o644); err != nil {
			t.Skip(err)
		}
	}
	done := make(chan []string, 1)
	go func() { done <- list(t, root, Options{}) }()
	select {
	case names := <-done:
		check(t, names, "a.txt")
	case <-time.After(5 * time.Second):
		t.Fatal("the walk waits for a named pipe")
	}
}

func TestNamedPipesInGitDir(t *testing.T) {
	for _, name := range []string{".git/commondir", ".git/config", ".git/info/exclude", ".git"} {
		root := t.TempDir()
		write(t, root, map[string]string{"a.txt": ""})
		if err := os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(filepath.Join(root, name), 0o644); err != nil {
			t.Skip(err)
		}
		done := make(chan []string, 1)
		go func() { done <- list(t, root, Options{}) }()
		select {
		case names := <-done:
			check(t, names, "a.txt")
		case <-time.After(5 * time.Second):
			t.Fatalf("the walk waits for the named pipe %s", name)
		}
	}
}
