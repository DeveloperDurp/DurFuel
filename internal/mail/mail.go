// Package mail provides provider-neutral email delivery and deterministic templates.
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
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
	for _, header := range []string{s.config.From, message.To, message.Subject} {
		if strings.ContainsAny(header, "\r\n") {
			return fmt.Errorf("%w: invalid header", ErrSMTP)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	address := net.JoinHostPort(s.config.Host, strconv.Itoa(s.config.Port))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("%w: dial: %w", ErrSMTP, err)
	}
	// Cancellation must interrupt a blocked greeting, TLS handshake or DATA write.
	var closeErr error
	closeConn := sync.OnceFunc(func() { closeErr = conn.Close() })
	stop := context.AfterFunc(ctx, closeConn)
	defer stop()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err == nil {
		err = s.deliver(conn, message)
	}
	closeConn()
	// Quit closes the connection after a successful delivery.
	if err == nil && !errors.Is(closeErr, net.ErrClosed) {
		err = closeErr
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		} else if errors.Is(err, os.ErrDeadlineExceeded) {
			err = context.DeadlineExceeded
		}
		return fmt.Errorf("%w: %w", ErrSMTP, err)
	}
	return nil
}

func (s SMTP) deliver(conn net.Conn, message Message) error {
	client, err := smtp.NewClient(conn, s.config.Host)
	if err != nil {
		return err
	}
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err = client.StartTLS(&tls.Config{ServerName: s.config.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if s.config.Username != "" || s.config.Password != "" {
		if ok, _ := client.Extension("AUTH"); !ok {
			return errors.New("SMTP authentication unavailable")
		}
		if err = client.Auth(smtp.PlainAuth("", s.config.Username, s.config.Password, s.config.Host)); err != nil {
			return err
		}
	}
	if err = client.Mail(s.config.From); err != nil {
		return err
	}
	if err = client.Rcpt(message.To); err != nil {
		return err
	}
	data, err := client.Data()
	if err != nil {
		return err
	}
	if err = writeMessage(data, s.config.From, message); err != nil {
		return err
	}
	if err = data.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func writeMessage(w io.Writer, from string, message Message) error {
	body := multipart.NewWriter(w)
	_, err := fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\n"+
		"Content-Type: multipart/alternative; boundary=%q\r\n\r\n", from, message.To, message.Subject, body.Boundary())
	if err != nil {
		return err
	}
	for _, part := range []struct{ kind, content string }{{"text/plain", message.Text}, {"text/html", message.HTML}} {
		writer, partErr := body.CreatePart(textproto.MIMEHeader{"Content-Type": {part.kind + "; charset=UTF-8"}})
		if partErr != nil {
			return partErr
		}
		if _, err = io.WriteString(writer, part.content); err != nil {
			return err
		}
	}
	return body.Close()
}

// Fake is a concurrency-safe test sender.
type Fake struct {
	err      error
	messages []Message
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
