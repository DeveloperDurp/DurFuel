package mail

import (
	"fmt"
	"html"
)

// LinkData supplies stable template values.
type LinkData struct {
	Email string
	Link  string
}

// PasswordReset renders the password reset message.
func PasswordReset(data LinkData) Message {
	return Message{
		To: data.Email, Subject: "Reset your password",
		Text: fmt.Sprintf("Use this link to reset your password: %s\n", data.Link),
		HTML: fmt.Sprintf(
			"<p>Use this link to reset your password:</p><p><a href=\"%s\">Reset password</a></p>",
			html.EscapeString(data.Link),
		),
	}
}

// EmailVerification renders the email verification message.
func EmailVerification(data LinkData) Message {
	return Message{
		To: data.Email, Subject: "Verify your account",
		Text: fmt.Sprintf("Use this link to verify your account: %s\n", data.Link),
		HTML: fmt.Sprintf(
			"<p>Use this link to verify your account:</p><p><a href=\"%s\">Verify account</a></p>",
			html.EscapeString(data.Link),
		),
	}
}
