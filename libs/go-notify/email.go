package go_notify

import (
	"bytes"
	"fmt"

	mail "github.com/wneessen/go-mail"
)

type smtpMailer struct {
	client *mail.Client
	from   From
}

func newMailer(opts *SMTPOptions) (Mailer, error) {
	if opts.Host == "" || opts.Port <= 0 || opts.From.Address == "" {
		return nil, fmt.Errorf("go-notify: smtp.enabled requires host + port + from.address")
	}
	clientOpts := []mail.Option{mail.WithPort(opts.Port)}
	if opts.Secure {
		clientOpts = append(clientOpts, mail.WithTLSPolicy(mail.TLSMandatory))
	}
	if opts.User != "" {
		clientOpts = append(clientOpts,
			mail.WithUsername(opts.User),
			mail.WithPassword(opts.Pass),
			mail.WithSMTPAuth(mail.SMTPAuthPlain),
		)
	}
	client, err := mail.NewClient(opts.Host, clientOpts...)
	if err != nil {
		return nil, err
	}
	return &smtpMailer{client: client, from: opts.From}, nil
}

func (m *smtpMailer) Send(payload EmailPayload) error {
	msg := mail.NewMsg()
	if m.from.Name != "" {
		if err := msg.FromFormat(m.from.Name, m.from.Address); err != nil {
			return err
		}
	} else if err := msg.From(m.from.Address); err != nil {
		return err
	}
	if len(payload.To) == 0 {
		return fmt.Errorf("go-notify: email requires at least one recipient")
	}
	if err := msg.To(payload.To...); err != nil {
		return err
	}
	if len(payload.CC) > 0 {
		if err := msg.Cc(payload.CC...); err != nil {
			return err
		}
	}
	if len(payload.BCC) > 0 {
		if err := msg.Bcc(payload.BCC...); err != nil {
			return err
		}
	}
	if payload.ReplyTo != "" {
		if err := msg.ReplyTo(payload.ReplyTo); err != nil {
			return err
		}
	}
	msg.Subject(payload.Subject)
	switch {
	case payload.Text != "" && payload.HTML != "":
		msg.SetBodyString(mail.TypeTextPlain, payload.Text)
		msg.AddAlternativeString(mail.TypeTextHTML, payload.HTML)
	case payload.HTML != "":
		msg.SetBodyString(mail.TypeTextHTML, payload.HTML)
	default:
		msg.SetBodyString(mail.TypeTextPlain, payload.Text)
	}
	for _, attachment := range payload.Attachments {
		name := attachment.Filename
		if name == "" {
			name = "attachment"
		}
		options := []mail.FileOption{}
		if attachment.ContentType != "" {
			options = append(options, mail.WithFileContentType(mail.ContentType(attachment.ContentType)))
		}
		if attachment.CID != "" {
			options = append(options, mail.WithFileContentID(attachment.CID))
		}
		if err := msg.AttachReader(name, bytes.NewReader(attachment.Content), options...); err != nil {
			return err
		}
	}
	return m.client.DialAndSend(msg)
}
