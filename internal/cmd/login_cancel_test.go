package cmd

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/auth"
)

type waitingAuthenticator struct{ waiting chan struct{} }

func (w waitingAuthenticator) Login(ctx context.Context, _ auth.Options) (*auth.Result, error) {
	close(w.waiting)
	<-ctx.Done()
	return nil, ctx.Err()
}

// main cancels the command context on the first Ctrl+C, so a waiting login
// must receive that context and return.
func TestLoginStopsWhenCommandContextIsCanceled(t *testing.T) {
	resetGlobalState()
	setupTestConfigDir(t)
	old := defaultAuthenticator
	t.Cleanup(func() { defaultAuthenticator = old })

	for _, args := range [][]string{{}, {"--device"}} {
		waiting := make(chan struct{})
		defaultAuthenticator = waitingAuthenticator{waiting}
		ctx, cancel := context.WithCancel(context.Background())
		cmd := NewLoginCmd()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(append(args, "--api-url", "https://api-dev.stackeye.io"))
		done := make(chan error, 1)
		go func() { done <- cmd.ExecuteContext(ctx) }()
		<-waiting
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("login %v returned %v, want context.Canceled", args, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("login %v ignored the canceled context", args)
		}
	}
}

func TestReadAnswer(t *testing.T) {
	in, out := io.Pipe()
	t.Cleanup(func() { _ = out.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readAnswer(ctx, in); !errors.Is(err, context.Canceled) {
		t.Fatalf("readAnswer() error = %v, want context.Canceled", err)
	}

	in2, out2 := io.Pipe()
	go func() { _, _ = io.WriteString(out2, "Yes\n") }()
	if got, err := readAnswer(context.Background(), in2); err != nil || got != "yes" {
		t.Fatalf("readAnswer() = %q, %v", got, err)
	}
}
