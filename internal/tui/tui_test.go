package tui_test

import (
	"errors"
	"testing"

	"cauldocs/internal/tui"
)

// TestErrUserCancelled verifies the sentinel error is correctly defined.
func TestErrUserCancelled(t *testing.T) {
	if tui.ErrUserCancelled == nil {
		t.Fatal("ErrUserCancelled must not be nil")
	}

	wrapped := errors.Join(tui.ErrUserCancelled)
	if !errors.Is(wrapped, tui.ErrUserCancelled) {
		t.Error("errors.Is should recognise tui.ErrUserCancelled through wrapping")
	}
}

// TestShowProgress ensures ShowProgress does not panic when called.
// Actual terminal output is not captured in this unit test.
func TestShowProgress(t *testing.T) {
	// Should not panic — this is the critical contract.
	tui.ShowProgress("testing progress output")
	tui.ShowProgress("") // empty string is valid
}

// TestShowLog ensures ShowLog does not panic for all known levels and unknown ones.
func TestShowLog(t *testing.T) {
	levels := []string{"debug", "info", "warn", "error", "unknown"}
	for _, lvl := range levels {
		tui.ShowLog(lvl, "test message for level "+lvl)
	}
	tui.ShowLog("debug", "") // empty message is valid
}
