package authctx

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"connectrpc.com/connect"
)

func TestExtract(t *testing.T) {
	tests := []struct {
		name    string
		header  string
		wantID  int64
		wantOK  bool
		wantErr bool
	}{
		{name: "absent is anonymous"},
		{name: "valid", header: "123", wantID: 123, wantOK: true},
		{name: "non-numeric", header: "abc", wantErr: true},
		{name: "zero", header: "0", wantErr: true},
		{name: "negative", header: "-5", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := http.Header{}
			if tt.header != "" {
				h.Set(UserIDHeader, tt.header)
			}
			ctx, err := extract(context.Background(), h)
			if tt.wantErr {
				if connect.CodeOf(err) != connect.CodeUnauthenticated {
					t.Fatalf("err = %v, want Unauthenticated", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			id, ok := UserID(ctx)
			if id != tt.wantID || ok != tt.wantOK {
				t.Fatalf("UserID = (%d, %v), want (%d, %v)", id, ok, tt.wantID, tt.wantOK)
			}
		})
	}
}

func TestPropagate(t *testing.T) {
	h := http.Header{}
	propagate(WithUserID(context.Background(), 99), h)
	if got := h.Get(UserIDHeader); got != "99" {
		t.Fatalf("header = %q, want 99", got)
	}
}

func TestRequireUserID(t *testing.T) {
	_, err := RequireUserID(context.Background())
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeUnauthenticated {
		t.Fatalf("err = %v, want Unauthenticated", err)
	}
}
