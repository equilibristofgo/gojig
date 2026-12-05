package styleharness

import (
	"errors"
	"testing"
)

type stubSender struct {
	err error
}

func (s stubSender) Send(_, _ string) error {
	return s.err
}

func TestService_Notify(t *testing.T) {
	tests := []struct {
		name      string
		recipient string
		sendErr   error
		wantErr   bool
	}{
		{
			name:      "envío correcto",
			recipient: "user@example.com",
			wantErr:   false,
		},
		{
			name:      "destinatario vacío",
			recipient: "",
			wantErr:   true,
		},
		{
			name:      "fallo del sender",
			recipient: "user@example.com",
			sendErr:   errors.New("timeout"),
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := NewService(stubSender{err: tt.sendErr})
			got, err := svc.Notify(tt.recipient, "hola")
			if (err != nil) != tt.wantErr {
				t.Fatalf("Notify() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got.Recipient != tt.recipient {
				t.Fatalf("Recipient = %q, want %q", got.Recipient, tt.recipient)
			}
		})
	}
}

