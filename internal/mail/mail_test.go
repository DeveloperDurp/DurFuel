package mail_test

import (
	"bufio"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net"
	stdmail "net/mail"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

func TestTemplates_render_recipient_subject_and_escaped_link(t *testing.T) {
	data := mail.LinkData{Email: "alice@example.com", Link: `https://example.test/?a=1&b="><img>`}
	for subject, message := range map[string]mail.Message{
		"Reset your password": mail.PasswordReset(data),
		"Verify your account": mail.EmailVerification(data),
	} {
		require.Equal(t, data.Email, message.To)
		require.Equal(t, subject, message.Subject)
		require.Contains(t, message.Text, data.Link)
		require.Contains(t, message.HTML, `href="https://example.test/?a=1&amp;b=&#34;&gt;&lt;img&gt;"`)
	}
}

func TestSMTP_rejects_header_injection_before_dialing(t *testing.T) {
	for _, bad := range []string{"x\ry", "x\ny"} {
		for _, m := range []mail.Message{{To: bad}, {Subject: bad}, {}} {
			from := "sender@example.test"
			if m == (mail.Message{}) {
				from = bad
			}
			err := mail.NewSMTP(mail.SMTPConfig{Host: "127.0.0.1", From: from}).Send(t.Context(), m)
			require.ErrorIs(t, err, mail.ErrSMTP)
			require.ErrorContains(t, err, "invalid header")
		}
	}
}

func TestSMTP_cancel_interrupts_stalled_ipv6_greeting(t *testing.T) {
	listener, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6loopback})
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	t.Cleanup(func() { require.NoError(t, listener.Close()) })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, portText, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	port, err := strconv.Atoi(portText)
	require.NoError(t, err)
	sender := mail.NewSMTP(mail.SMTPConfig{Host: "::1", Port: port})
	done := make(chan error, 1)
	go func() { done <- sender.Send(ctx, mail.Message{}) }()
	require.NoError(t, listener.SetDeadline(time.Now().Add(3*time.Second)))
	conn, err := listener.Accept()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })
	cancel()
	select {
	case err = <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("SMTP did not stop after cancellation")
	}
}

func TestSMTP_sends_without_auth_when_credentials_empty(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = listener.Close() }()

	var payload strings.Builder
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
				} else {
					if _, writeErr := payload.WriteString(line); writeErr != nil {
						done <- writeErr
						return
					}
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
		To: "demo@fueltracker.local", Subject: "Verify", Text: "verify\r\n--boundary\r\nstill text", HTML: "<p>verify</p>",
	})
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if serverErr := <-done; serverErr != nil {
		t.Fatalf("mock SMTP server error: %v", serverErr)
	}

	parsed, err := stdmail.ReadMessage(strings.NewReader(payload.String()))
	require.NoError(t, err)
	kind, params, err := mime.ParseMediaType(parsed.Header.Get("Content-Type"))
	require.NoError(t, err)
	require.Equal(t, "multipart/alternative", kind)
	require.NotEqual(t, "boundary", params["boundary"])
	reader := multipart.NewReader(parsed.Body, params["boundary"])
	for _, expected := range []string{"verify\r\n--boundary\r\nstill text", "<p>verify</p>"} {
		part, partErr := reader.NextPart()
		require.NoError(t, partErr)
		content, readErr := io.ReadAll(part)
		require.NoError(t, readErr)
		require.Equal(t, expected, string(content))
	}
	_, err = reader.NextPart()
	require.ErrorIs(t, err, io.EOF)
}
