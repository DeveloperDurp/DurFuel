package mail_test

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

func TestFakeMailer_captures_deterministic_message_and_failures(t *testing.T) {
	// Given
	fake := mail.NewFake()
	email := mail.Message{To: "alice@example.com", Subject: "Verify your account", Text: "verify: https://example.test/verify"}

	// When
	err := fake.Send(context.Background(), email)

	// Then
	if err != nil || len(fake.Messages()) != 1 || fake.Messages()[0] != email {
		t.Fatalf("captured mail = %#v, %v", fake.Messages(), err)
	}
	fake.SetError(errors.New("smtp unavailable"))
	failure := fake.Send(context.Background(), email)
	if failure == nil {
		t.Fatal("mailer failure was swallowed")
	}
}

func TestTemplates_are_deterministic(t *testing.T) {
	// Given
	data := mail.LinkData{Email: "alice@example.com", Link: "https://example.test/reset"}

	// When
	first := mail.PasswordReset(data)
	second := mail.PasswordReset(data)

	// Then
	if first != second || first.Text == "" || first.HTML == "" {
		t.Fatalf("template is not deterministic: %#v %#v", first, second)
	}
}

func TestSMTP_sends_without_auth_when_credentials_empty(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()

	done := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			done <- acceptErr
			return
		}
		defer func() { _ = conn.Close() }()
		write := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
		write("220 test.local ESMTP")
		reader := bufio.NewReader(conn)
		inData := false
		for {
			line, readErr := reader.ReadString('\n')
			if readErr != nil {
				done <- readErr
				return
			}
			trimmed := strings.TrimRight(line, "\r\n")
			if inData {
				if trimmed == "." {
					inData = false
					write("250 OK")
				}
				continue
			}
			upper := strings.ToUpper(trimmed)
			switch {
			case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
				write("250-test.local")
				write("250 SIZE 1048576")
			case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
				write("250 OK")
			case upper == "DATA":
				inData = true
				write("354 End data with <CR><LF>.<CR><LF>")
			case upper == "QUIT":
				write("221 Bye")
				done <- nil
				return
			default:
				write("500 Unexpected command: " + trimmed)
			}
		}
	}()

	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatalf("split host port: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}

	sender := mail.NewSMTP(mail.SMTPConfig{Host: host, Port: port, From: "noreply@fueltracker.local"})
	err = sender.Send(context.Background(), mail.Message{
		To: "demo@fueltracker.local", Subject: "Verify", Text: "verify", HTML: "<p>verify</p>",
	})
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if serverErr := <-done; serverErr != nil {
		t.Fatalf("mock SMTP server error: %v", serverErr)
	}
}
