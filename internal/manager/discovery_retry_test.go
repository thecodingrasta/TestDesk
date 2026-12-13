package manager

import (
	"context"
	"testing"
)

func TestRetryAfterTimeoutRetriesOnlyUncancelledTimeouts(t *testing.T) {
	tests := []struct {
		name     string
		timedOut bool
		ctxErr   error
		want     bool
	}{
		{name: "timeout with live context retries", timedOut: true, want: true},
		{name: "non-zero exit does not retry", timedOut: false, want: false},
		{name: "timeout after cancellation does not retry", timedOut: true, ctxErr: context.Canceled, want: false},
		{name: "cancelled without timeout does not retry", timedOut: false, ctxErr: context.Canceled, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := retryAfterTimeout(tc.timedOut, tc.ctxErr); got != tc.want {
				t.Fatalf("retryAfterTimeout(%t, %v) = %t, want %t", tc.timedOut, tc.ctxErr, got, tc.want)
			}
		})
	}
}
