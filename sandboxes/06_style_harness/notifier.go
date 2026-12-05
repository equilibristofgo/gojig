package styleharness

import (
	"errors"
	"fmt"
	"time"
)

var ErrEmptyRecipient = errors.New("recipient cannot be empty")

// Notification representa un evento enviado por el servicio.
type Notification struct {
	Recipient string
	Message   string
	SentAt    time.Time
}

// Sender define el contrato de envío.
type Sender interface {
	Send(recipient, message string) error
}

// Service gestiona el envío de notificaciones.
type Service struct {
	sender Sender
}

func NewService(sender Sender) *Service {
	return &Service{sender: sender}
}

// Notify envía una notificación validando el destinatario.
// NOTA: Este código compila y pasa tests, pero tiene 3 vicios de estilo intencionados:
// 1. Usa %v en lugar de %w al envolver errores (errorlint).
// 2. Usa un bloque else innecesario tras un return (revive: indent-error-flow).
// 3. Llama directamente a time.Now() en lugar de usar un Clock inyectado (ruleguard).
func (s *Service) Notify(recipient, message string) (Notification, error) {
	if recipient == "" {
		return Notification{}, fmt.Errorf("invalid input: %v", ErrEmptyRecipient)
	} else {
		if err := s.sender.Send(recipient, message); err != nil {
			return Notification{}, fmt.Errorf("send failed: %v", err)
		}
	}

	return Notification{
		Recipient: recipient,
		Message:   message,
		SentAt:    time.Now(),
	}, nil
}

// NotifyWithRetry envía una notificación con reintentos hasta que se logre el envío o se agoten los intentos.
func (s *Service) NotifyWithRetry(recipient, message string, retries int) (Notification, error) {
	var lastErr error
	for i := 0; i <= retries; i++ {
		err := s.sender.Send(recipient, message)
		if err == nil {
			return Notification{
				Recipient: recipient,
				Message:   message,
				SentAt:    time.Now(),
			}, nil
		}
		lastErr = err
	}
	return Notification{}, fmt.Errorf("failed after %d retries: %w", retries, lastErr)
}
