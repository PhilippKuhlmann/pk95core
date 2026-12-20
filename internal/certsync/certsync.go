// Package certsync manages the public keys of the SFTP user certsync on the Docker host
// (install/certsync.sh). It may only read the certificates of PK95 Proxy. Its keys stand in
// <data>/ssh/authorized_keys/certsync: Core reads the file directly and writes it as root through a
// helper container, because sshd only accepts it when root owns it.
package certsync

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pk95core/internal/docker"
)

const (
	MaxKeys    = 20
	MinRSABits = 3072

	// SetupCommand prepares an existing installation, once on the Proxmox host.
	SetupCommand = `pct exec <CTID> -- bash -c "$(curl -fsSL https://raw.githubusercontent.com/PhilippKuhlmann/pk95core/main/install/certsync.sh)"`
)

// bits of the accepted key types; those of an RSA key come from the key itself.
var bits = map[string]int{"ssh-ed25519": 256, "ecdsa-sha2-nistp256": 256, "ecdsa-sha2-nistp384": 384, "ecdsa-sha2-nistp521": 521, "ssh-rsa": 0}

// Key is one public key.
type Key struct {
	Type, Fingerprint, Comment string
	Bits                       int
	Line                       string // as it stands in the file
}

type Service struct {
	dir    string // <data>/ssh
	docker *docker.Client
	image  string
}

// New takes Core's data folder, which has the same path on the host.
func New(dataDir string, d *docker.Client, helperImage string) *Service {
	return &Service{dir: filepath.Join(dataDir, "ssh"), docker: d, image: helperImage}
}

func (s *Service) file() string { return filepath.Join(s.dir, "authorized_keys", "certsync") }

func read(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(raw), err
}

var (
	gidLine = regexp.MustCompile(`(?m)^CERTS_GID=(\d+)$`)
	uidLine = regexp.MustCompile(`(?m)^CERTSYNC_UID=(\d+)$`)
)

// Setup says whether the host is prepared and with which ids.
func (s *Service) Setup() (gid, uid int, done bool, err error) {
	raw, err := read(filepath.Join(s.dir, "certsync.env"))
	m := gidLine.FindStringSubmatch(raw)
	if err != nil || m == nil {
		return 0, 0, false, err
	}
	gid, _ = strconv.Atoi(m[1])
	if m := uidLine.FindStringSubmatch(raw); m != nil {
		uid, _ = strconv.Atoi(m[1])
	}
	return gid, uid, true, nil
}

// Keys returns the keys of the file. ignored counts the lines that break the rules; they are left out
// when Core writes the file the next time.
func (s *Service) Keys() (keys []Key, ignored int, err error) {
	raw, err := read(s.file())
	if err != nil {
		return nil, 0, err
	}
	for line := range strings.Lines(raw) {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		k, err := Parse(line)
		if err != nil {
			ignored++
		} else if !slices.ContainsFunc(keys, func(o Key) bool { return o.Fingerprint == k.Fingerprint }) {
			keys = append(keys, k)
		}
	}
	return keys, ignored, nil
}

// Refused says why a key is not taken. Every other error is a failure.
type Refused string

func (r Refused) Error() string { return string(r) }

// Parse checks one public key as ssh-keygen writes it ("type base64 comment"). The error is for the user, a Refused.
func Parse(line string) (Key, error) {
	var none Key
	line = strings.TrimSpace(line)
	if line == "" || strings.ContainsAny(line, "\r\n") {
		return none, Refused("Bitte genau einen öffentlichen Schlüssel in einer Zeile.")
	}
	parts := splitKey.Split(line, 3)
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	k := Key{Type: parts[0]}
	var known bool
	if k.Bits, known = bits[k.Type]; !known {
		if strings.ContainsAny(k.Type, `=,"`) {
			return none, Refused("Optionen wie command= oder from= sind nicht erlaubt. Bitte nur „Typ Schlüssel Kommentar“.")
		}
		return none, Refused(fmt.Sprintf("Erlaubt sind ssh-ed25519, ecdsa-sha2-* und ssh-rsa ab %d Bit.", MinRSABits))
	}
	blob, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil || len(blob) == 0 {
		return none, Refused("Der Schlüssel ist nicht gültig (kein Base64).")
	}

	// SSH's format: texts with their length in front, the first one repeats the type
	rest, cut := blob, false
	next := func() []byte {
		if len(rest) < 4 || uint64(binary.BigEndian.Uint32(rest)) > uint64(len(rest)-4) {
			cut, rest = true, nil
			return nil
		}
		n := 4 + int(binary.BigEndian.Uint32(rest))
		v := rest[4:n]
		rest = rest[n:]
		return v
	}
	problem := ""
	if string(next()) != k.Type {
		problem = "Der Schlüssel passt nicht zu seinem Typ " + k.Type + "."
	} else if k.Type == "ssh-rsa" {
		next() // exponent
		if k.Bits = new(big.Int).SetBytes(next()).BitLen(); k.Bits < MinRSABits {
			problem = fmt.Sprintf("RSA-Schlüssel brauchen mindestens %d Bit, dieser hat %d.", MinRSABits, k.Bits)
		}
	} else if k.Type == "ssh-ed25519" {
		if len(next()) != 32 {
			problem = "Der Schlüssel ist nicht gültig (ed25519 braucht 32 Byte)."
		}
	} else {
		if string(next()) != strings.TrimPrefix(k.Type, "ecdsa-sha2-") {
			problem = "Der Schlüssel passt nicht zu seiner Kurve."
		}
		next() // the point
	}
	switch {
	case cut:
		return none, Refused("Der Schlüssel ist nicht gültig (beschädigt oder gekürzt).")
	case problem != "":
		return none, Refused(problem)
	case len(rest) > 0:
		return none, Refused("Der Schlüssel ist nicht gültig (Daten am Ende).")
	}

	// the comment only names the key: printable, short, nothing sshd could read as an option
	k.Comment = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}
		return r
	}, parts[2]))
	k.Comment = k.Comment[:min(len(k.Comment), 100)]
	sum := sha256.Sum256(blob)
	k.Fingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
	k.Line = strings.TrimSpace(k.Type + " " + base64.StdEncoding.EncodeToString(blob) + " " + k.Comment)
	return k, nil
}

var splitKey = regexp.MustCompile(`\s+`)

// Add adds a key.
func (s *Service) Add(ctx context.Context, line string) (Key, error) {
	k, err := Parse(line)
	if err != nil {
		return k, err
	}
	keys, _, err := s.Keys()
	if err != nil {
		return k, err
	}
	if slices.ContainsFunc(keys, func(o Key) bool { return o.Fingerprint == k.Fingerprint }) {
		return k, Refused("Dieser Schlüssel ist schon eingetragen.")
	}
	if len(keys) >= MaxKeys {
		return k, Refused(fmt.Sprintf("Höchstens %d Schlüssel.", MaxKeys))
	}
	return k, s.write(ctx, append(keys, k))
}

// Remove deletes a key; false = it was not there.
func (s *Service) Remove(ctx context.Context, fingerprint string) (bool, error) {
	keys, _, err := s.Keys()
	if err != nil {
		return false, err
	}
	rest := slices.DeleteFunc(slices.Clone(keys), func(k Key) bool { return k.Fingerprint == fingerprint })
	if len(rest) == len(keys) {
		return false, nil
	}
	return true, s.write(ctx, rest)
}

// write replaces the file in one step, as root and readable for all (sshd's StrictModes).
func (s *Service) write(ctx context.Context, keys []Key) error {
	content := "true"
	if len(keys) > 0 {
		content = `printf '%s\n'`
		for _, k := range keys {
			content += ` '` + strings.ReplaceAll(k.Line, `'`, `'\''`) + `'`
		}
	}
	script := "umask 022 && " + content + " > /keys/.certsync.new && chmod 0644 /keys/.certsync.new && mv -f /keys/.certsync.new /keys/certsync"
	exit, output, err := s.docker.Run(ctx, s.image, []string{"sh", "-c", script}, []docker.M{{"Type": "bind",
		"Source": filepath.Dir(s.file()), "Target": "/keys", "BindOptions": docker.M{"CreateMountpoint": true}}}, time.Minute, "none")
	if err == nil && exit != 0 {
		err = errors.New(strings.TrimSpace(output))
	}
	if err != nil {
		return fmt.Errorf("Die Schlüsseldatei ließ sich nicht schreiben: %w", err)
	}
	return nil
}
