package notify

import (
	"os"
	"strings"
	"testing"
)

// TestRealMailServer sends over a real Postfix (tools/mail/ci.sh, on GitHub); the script then looks into the
// mailbox.
func TestRealMailServer(t *testing.T) {
	host, password := os.Getenv("PK95_MAIL_HOST"), os.Getenv("PK95_MAIL_PASSWORD")
	if host == "" {
		t.Skip("PK95_MAIL_HOST fehlt")
	}
	send := func(subject string, change Config) error {
		c := Config{"host": host, "port": "587", "encryption": "tls", "username": "core@example.com", "password": password, "from": "core@example.com", "to": "admin@example.com"}
		for k, v := range change {
			c[k] = v
		}
		return sendMail(t.Context(), c, subject, "Grüße von PK95 Core.\n.\nDie Zeile mit dem Punkt beendet die Mail nicht. "+strings.Repeat("Lang ", 60))
	}
	if err := send("Prüfung über STARTTLS: äöü €", nil); err != nil {
		t.Error("STARTTLS:", err)
	}
	if err := send("Prüfung über TLS: äöü €", Config{"port": "465", "encryption": "ssl"}); err != nil {
		t.Error("TLS:", err)
	}
	for what, change := range map[string]Config{
		"falsches Passwort":        {"password": "falsch"},
		"fremder Name":             {"host": "localhost"},
		"fremder Name, TLS":        {"host": "localhost", "port": "465", "encryption": "ssl"},
		"TLS auf dem Port für 587": {"encryption": "ssl"},
	} {
		if err := send("darf nicht ankommen", change); err == nil {
			t.Errorf("%s: kein Fehler", what)
		} else {
			t.Logf("%s: %v", what, err)
		}
	}
}
