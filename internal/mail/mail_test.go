package mail_test

import (
	"context"
	"errors"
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
