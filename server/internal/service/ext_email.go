// FORK: generic HTML message used by the fork's notifications (internal/ext).
package service

import (
	"fmt"

	"github.com/resend/resend-go/v2"
)

// SendHTML delivers one message. Subject must be plain text without control
// characters and every user value in htmlBody already escaped. Delivery
// priority matches the other messages: SMTP relay, Resend API, DEV stdout.
func (s *EmailService) SendHTML(to, subject, htmlBody string) error {
	if s.smtpHost != "" {
		return s.sendSMTP(to, subject, htmlBody)
	}
	if s.client == nil {
		fmt.Printf("[DEV] Email to %s: %s\n", to, subject)
		return nil
	}
	_, err := s.client.Emails.Send(&resend.SendEmailRequest{From: s.fromEmail, To: []string{to}, Subject: subject, Html: htmlBody})
	return err
}
