#!/bin/sh
# Sends mails of PK95 Core over a real mail server (Postfix and Dovecot) and looks whether they arrive as written.
# Only for a machine of its own: it writes to /etc/hosts.
set -eu
cd "$(dirname "$0")/../.."
if [ -z "${CI:-}" ]; then echo "Nur auf einem Testrechner (CI=1)" >&2; exit 1; fi
host=mail.example.com
work=$(mktemp -d)
password=$(openssl rand -hex 16)

mkdir "$work/ssl" "$work/config"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=$host" -addext "subjectAltName=DNS:$host" \
    -keyout "$work/ssl/key.pem" -out "$work/ssl/cert.pem" 2>/dev/null
chmod -R a+rX "$work"
echo "127.0.0.1 $host" | sudo tee -a /etc/hosts >/dev/null

docker run -d --name mail --hostname $host -p 127.0.0.1:465:465 -p 127.0.0.1:587:587 \
    -v "$work/ssl:/ssl:ro" -v "$work/config:/tmp/docker-mailserver" \
    -e SSL_TYPE=manual -e SSL_CERT_PATH=/ssl/cert.pem -e SSL_KEY_PATH=/ssl/key.pem \
    -e ENABLE_CLAMAV=0 -e ENABLE_AMAVIS=0 -e ENABLE_SPAMASSASSIN=0 -e ENABLE_OPENDKIM=0 -e ENABLE_OPENDMARC=0 -e ENABLE_POLICYD_SPF=0 \
    ghcr.io/docker-mailserver/docker-mailserver:14 >/dev/null
# it waits for the first account
for user in core admin; do
    i=0
    until docker exec mail setup email add $user@example.com "$password" >/dev/null 2>&1; do
        i=$((i + 1)); [ $i -lt 30 ] || { docker logs mail; exit 1; }; sleep 2
    done
done
i=0
until docker exec mail doveadm auth test core@example.com "$password" >/dev/null 2>&1 &&
    openssl s_client -connect $host:465 -brief </dev/null >/dev/null 2>&1 && nc -z $host 587; do
    i=$((i + 1)); [ $i -lt 60 ] || { docker logs mail; exit 1; }; sleep 2
done

SSL_CERT_FILE="$work/ssl/cert.pem" PK95_MAIL_HOST=$host PK95_MAIL_PASSWORD="$password" \
    go test ./internal/notify -run TestRealMailServer -v -count=1 || { docker logs --tail 40 mail; exit 1; }

i=0
until [ "$(docker exec mail doveadm search -u admin@example.com ALL | wc -l)" -ge 2 ]; do
    i=$((i + 1)); [ $i -lt 30 ] || { docker logs --tail 40 mail; exit 1; }; sleep 1
done
docker exec mail doveadm fetch -u admin@example.com 'text' ALL | python3 -c '
import email, email.policy, sys
mails = [m for m in sys.stdin.read().split("text:\n")[1:]]
assert len(mails) == 2, len(mails)
seen = set()
for raw in mails:
    m = email.message_from_string(raw.replace("\f", ""), policy=email.policy.default)
    text = m.get_content()
    seen.add(str(m["subject"]))
    assert "Grüße von PK95 Core.\n.\nDie Zeile mit dem Punkt beendet die Mail nicht. Lang Lang" in text.replace("\r", ""), text
    assert str(m["from"]) == "core@example.com" and m["message-id"] and m["date"], m.items()
assert seen == {"Prüfung über STARTTLS: äöü €", "Prüfung über TLS: äöü €"}, seen
print("Beide Mails sind richtig angekommen.")'
# both came encrypted and signed in (the server takes the line about it out of the mail itself)
docker exec mail sh -c 'cat /var/log/mail/mail.log' > "$work/log"
for service in submission submissions; do
    grep -q "postfix/$service/smtpd.*TLS connection established" "$work/log" &&
        grep -q "postfix/$service/smtpd.*sasl_username=core@example.com" "$work/log" ||
        { grep "postfix/subm" "$work/log" | tail -20; echo "$service: nicht verschlüsselt oder nicht angemeldet"; exit 1; }
done
echo "Beide kamen verschlüsselt und angemeldet."
