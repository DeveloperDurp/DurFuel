// Package mail provides provider-neutral email delivery and deterministic templates.
package mail

import (
	"context"
	"errors"
	"fmt"
	"net/smtp"
	"strings"
	"sync"
)

// ErrSMTP identifies an SMTP delivery failure.
var ErrSMTP = errors.New("smtp delivery failed")

// Message is the provider-neutral email representation.
type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string
}

// Sender delivers email messages.
type Sender interface {
	Send(context.Context, Message) error
}

// SMTPConfig configures the standard-library SMTP adapter.
type SMTPConfig struct {
	Host     string
	From     string
	Username string
	Password string
	Port     int
}

// SMTP sends multipart messages through an SMTP server.
type SMTP struct{ config SMTPConfig }

// NewSMTP constructs an SMTP sender.
func NewSMTP(config SMTPConfig) SMTP { return SMTP{config: config} }

// Send delivers one message without logging its contents.
func (s SMTP) Send(ctx context.Context, message Message) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("send mail: %w", err)
	}
	parts := []string{
		"From: " + s.config.From, "To: " + message.To, "Subject: " + message.Subject,
		"MIME-Version: 1.0", "Content-Type: multipart/alternative; boundary=boundary", "",
		"--boundary", "Content-Type: text/plain; charset=UTF-8", "", message.Text,
		"--boundary", "Content-Type: text/html; charset=UTF-8", "", message.HTML,
		"--boundary--", "",
	}
	header := strings.Join(parts, "\r\n")
	var auth smtp.Auth
	if s.config.Username != "" || s.config.Password != "" {
		auth = smtp.PlainAuth("", s.config.Username, s.config.Password, s.config.Host)
	}
	address := fmt.Sprintf("%s:%d", s.config.Host, s.config.Port)
	mailErr := smtp.SendMail(address, auth, s.config.From, []string{message.To}, []byte(header))
	if mailErr != nil {
		return fmt.Errorf("%w: %w", ErrSMTP, mailErr)
	}
	return nil
}

// Fake is a concurrency-safe test sender.
type Fake struct { //nolint:govet // mutex remains last to keep captured-message fields together.
	messages []Message
	err      error
	mu       sync.RWMutex
}

// NewFake constructs an empty sender fake.
func NewFake() *Fake { return &Fake{} }

// Send captures a message unless a configured failure is active.
func (f *Fake) Send(_ context.Context, message Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.messages = append(f.messages, message)
	return nil
}

// Messages returns a copy of captured messages.
func (f *Fake) Messages() []Message {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return append([]Message(nil), f.messages...)
}

// SetError configures the failure returned by future sends.
func (f *Fake) SetError(err error) { f.mu.Lock(); defer f.mu.Unlock(); f.err = err }
