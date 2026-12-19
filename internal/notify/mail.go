package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// sendMail sends a text over the SMTP server of a channel. "ssl" speaks TLS from the start, the others
// change to TLS when the server offers it; with "tls" a password never goes over an open connection.
func sendMail(ctx context.Context, c Config, subject, text string) error {
	from, err := mail.ParseAddress(c["from"])
	if err != nil {
		return errors.New("Die Absenderadresse ist ungültig.")
	}
	to, err := mail.ParseAddress(c["to"])
	if err != nil {
		return errors.New("Die Empfängeradresse ist ungültig.")
	}
	fail := func(err error) error { return fmt.Errorf("Mailserver: %w", err) }

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	secure := &tls.Config{ServerName: c["host"]}
	address := net.JoinHostPort(c["host"], c["port"])
	var conn net.Conn
	if c["encryption"] == "ssl" {
		conn, err = (&tls.Dialer{Config: secure}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return fail(err)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)

	client, err := smtp.NewClient(conn, c["host"])
	if err != nil {
		return fail(err)
	}
	if err := client.Hello("[127.0.0.1]"); err != nil { // as 1.x did: the container has no real name
		return fail(err)
	}
	encrypted := c["encryption"] == "ssl"
	if offered, _ := client.Extension("STARTTLS"); offered && !encrypted {
		if err := client.StartTLS(secure); err != nil {
			return fail(err)
		}
		encrypted = true
	}
	if c["username"] != "" {
		if !encrypted && c["encryption"] != "none" {
			return errors.New("Der Mailserver bietet kein STARTTLS an. Das Passwort wurde nicht gesendet.")
		}
		if offered, methods := client.Extension("AUTH"); offered {
			if err := client.Auth(&login{c["username"], c["password"], strings.Fields(methods)}); err != nil {
				return fail(err)
			}
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return fail(err)
	}
	if err := client.Rcpt(to.Address); err != nil {
		return fail(err)
	}
	w, err := client.Data()
	if err != nil {
		return fail(err)
	}
	if _, err := w.Write(message(from.Address, to.Address, subject, text, time.Now())); err != nil {
		return fail(err)
	}
	if err := w.Close(); err != nil {
		return fail(err)
	}
	client.Quit() // the server has the mail already
	return nil
}

func message(from, to, subject, text string, now time.Time) []byte {
	_, domain, _ := strings.Cut(from, "@")
	subject = strings.Join(strings.Fields(subject), " ")
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", "<" + from + ">"}, {"To", "<" + to + ">"}, {"Subject", mime.QEncoding.Encode("utf-8", subject)},
		{"Date", now.Format(time.RFC1123Z)}, {"Message-ID", "<" + strings.ToLower(rand.Text()) + "@" + domain + ">"},
		{"MIME-Version", "1.0"}, {"Content-Type", "text/plain; charset=utf-8"}, {"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	body := quotedprintable.NewWriter(&b)
	body.Write([]byte(strings.ReplaceAll(text, "\n", "\r\n") + "\r\n"))
	body.Close()
	return b.Bytes()
}

// login signs in with PLAIN, or with LOGIN for servers that know nothing else.
type login struct {
	username, password string
	methods            []string
}

func (l *login) Start(*smtp.ServerInfo) (string, []byte, error) {
	for _, m := range l.methods {
		if strings.EqualFold(m, "PLAIN") {
			return "PLAIN", []byte("\x00" + l.username + "\x00" + l.password), nil
		}
	}
	for _, m := range l.methods {
		if strings.EqualFold(m, "LOGIN") {
			return "LOGIN", nil, nil
		}
	}
	return "", nil, errors.New("keine passende Anmeldung (PLAIN oder LOGIN)")
}

func (l *login) Next(question []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch q := strings.ToLower(string(question)); {
	case strings.HasPrefix(q, "user"):
		return []byte(l.username), nil
	case strings.HasPrefix(q, "pass"):
		return []byte(l.password), nil
	}
	return nil, errors.New("unerwartete Rückfrage bei der Anmeldung")
}
