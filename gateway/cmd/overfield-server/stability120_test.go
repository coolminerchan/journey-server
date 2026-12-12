package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestAuditStop(t *testing.T) {
	if os.Getenv("MIAO_REVIEW_STOP_CHILD") == "1" {
		caught := make(chan os.Signal, 1)
		signal.Notify(caught, os.Interrupt, syscall.SIGTERM)
		if err := os.WriteFile("probe.ready", []byte("ready"), 0600); err != nil {
			panic(err)
		}
		select {
		case <-caught:
			if err := os.WriteFile("probe.failed", []byte("after signal"), 0600); err != nil {
				panic(err)
			}
			os.Exit(1)
		case <-time.After(5 * time.Second):
			os.Exit(7)
		}
	}
	d := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := serverConfig{Listen: "127.0.0.1:0", CheckListen: "127.0.0.1:0", Accounts: filepath.Join(d, "accounts.json"), PackDir: d, Lolo: &loloConfig{Executable: exe, WorkingDirectory: d, probeAddress: "127.0.0.1:19333"}}
	if err := os.WriteFile(cfg.Accounts, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Setenv("MIAO_REVIEW_STOP_CHILD", "1")
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		for i := 0; i < 100; i++ {
			if _, err := os.Stat(filepath.Join(d, "probe.ready")); err == nil {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
	}()
	result := serve(ctx, cfg, io.Discard)
	<-done
	if _, err := os.Stat(filepath.Join(d, "probe.failed")); err != nil {
		t.Fatalf("child signal missing; result=%v err=%v", result, err)
	}
	t.Logf("child received stop, exit=1; gateway returned=%v", result)
	if result == nil {
		t.Error("shutdown failure not propagated")
	}
}
