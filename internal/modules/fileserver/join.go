package fileserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"pk95core/internal/apps"
	"pk95core/internal/modules"
)

// The file server never talks to PK95 AD itself, Core takes it into the domain:
//
//  1. the domain and its controller, from PK95 AD
//  2. the DNS record of the server there. One that points elsewhere stops the join and stays as it is.
//  3. a computer account with the data to join offline (the "blob"), from PK95 AD
//  4. the request to join, with the blob, to the file server
//
// The blob carries the password of the new account. It only goes from one answer into one request: never
// into a field of the page, the database, a log or an error message. With the password of a domain admin
// instead, step 3 falls away; that one is not kept either.
//
// DNS comes before the account, so that a second try finds the record instead of half an account.

// reasons why a join stopped before the file server was asked
type reason int

const (
	other      reason = iota // no domain, or DNS
	accountSet               // the computer account exists: it can be reset
	noBlob                   // no blob for another reason: the admin password is the other way
)

// stopped is a join that did not get to the file server. Its text never holds a part of a request.
type stopped struct {
	text   string
	why    reason
	fields map[string]string // what PK95 AD says about fields of the form
}

func (e *stopped) Error() string { return e.text }

type joinRequest struct {
	Hostname, IP, IPMode string
	SystemDisk           bool
	Again                bool         // the server is in the domain already
	Reset                bool         // the computer account gets a new password
	Admin                *credentials // instead of the blob
}

type credentials struct{ user, password string }

// String keeps the password out of logs.
func (credentials) String() string { return "Zugangsdaten" }

type domain struct {
	Realm   string     `json:"realm"`
	NetBIOS string     `json:"netbios_domain"`
	DC      controller `json:"dc"`
}

type controller struct {
	Hostname string `json:"hostname"`
	IP       string `json:"ip"`
}

// UnmarshalJSON also takes the bare name, as the state of the file server has it.
func (d *controller) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &d.Hostname) == nil {
		return nil
	}
	type plain controller
	return json.Unmarshal(raw, (*plain)(d))
}

// join returns the answer of the file server, a *stopped for a step before it.
func join(ctx context.Context, file, ad *apps.Client, r joinRequest) (*apps.Response, error) {
	d, err := domainOf(ctx, ad)
	if err != nil {
		return nil, err
	}
	fqdn := r.Hostname + "." + d.Realm
	body := map[string]any{}
	if !r.Again {
		if err := ensureDNS(ctx, ad, d.Realm, fqdn, r.IP); err != nil {
			return nil, err
		}
		body = map[string]any{"hostname": r.Hostname, "ip": r.IP, "ip_mode": r.IPMode, "allow_system_disk": r.SystemDisk,
			"realm": d.Realm, "workgroup": d.NetBIOS, "dc": d.DC}
	}
	if r.Admin != nil {
		body["join_user"], body["join_password"] = r.Admin.user, r.Admin.password
	} else if body["odj"], err = blob(ctx, ad, r.Hostname, fqdn, r.Reset); err != nil {
		return nil, err
	}
	return file.Post(ctx, map[bool]string{false: "/api/setup", true: "/api/join"}[r.Again], body)
}

func domainOf(ctx context.Context, ad *apps.Client) (*domain, error) {
	res, err := ad.Get(ctx, "/api/domain", nil)
	if err != nil {
		return nil, err
	}
	if res.Status == http.StatusConflict {
		return nil, &stopped{text: "Die Domäne in PK95 AD ist noch nicht eingerichtet."}
	}
	if !res.OK() {
		return nil, &stopped{text: "PK95 AD liefert die Domäne nicht: " + said(res)}
	}
	var d domain
	if err := res.JSON(&d); err != nil {
		return nil, err
	}
	if d.Realm = strings.ToLower(strings.TrimSpace(d.Realm)); d.Realm == "" {
		return nil, &stopped{text: "PK95 AD liefert keine Domäne."}
	}
	return &d, nil
}

// ensureDNS creates the A record unless it is there with that address.
func ensureDNS(ctx context.Context, ad *apps.Client, zone, fqdn, ip string) error {
	path := modules.Path("/api/dns/zones/%s/records", zone)
	res, err := ad.Get(ctx, path, url.Values{"q": {fqdn}})
	if err != nil {
		return err
	}
	if !res.OK() {
		return &stopped{text: "Die DNS-Einträge von PK95 AD lassen sich nicht lesen: " + said(res)}
	}
	var records []struct {
		Name  string `json:"name"`
		Type  string `json:"type"`
		Value string `json:"value"`
	}
	if err := res.JSON(&records); err != nil {
		return err
	}
	there := false
	for _, r := range records {
		if !strings.EqualFold(strings.TrimRight(r.Name, "."), fqdn) {
			continue
		}
		if r.Type != "A" || strings.TrimSpace(r.Value) != ip {
			return &stopped{text: fmt.Sprintf("Der DNS-Name %s zeigt schon auf %s (%s). Wähle einen anderen Servernamen oder ändere den Eintrag in PK95 AD unter DNS.", fqdn, r.Value, r.Type)}
		}
		there = true
	}
	if there {
		return nil
	}
	res, err = ad.Post(ctx, path, map[string]any{"name": fqdn, "type": "A", "value": ip, "ttl": 900})
	if err != nil {
		return err
	}
	if !res.OK() {
		return &stopped{text: fmt.Sprintf("Der DNS-Eintrag %s → %s ließ sich nicht anlegen: %s", fqdn, ip, said(res))}
	}
	return nil
}

// blob creates the computer account, or resets it, and returns what the server needs to join with it.
func blob(ctx context.Context, ad *apps.Client, hostname, fqdn string, reset bool) (string, error) {
	res, err := ad.Post(ctx, "/api/computers/odj", map[string]any{"name": hostname, "dns_hostname": fqdn, "description": app, "reset": reset})
	if err != nil {
		return "", err
	}
	if res.OK() {
		var made struct {
			Blob string `json:"odj"`
		}
		if json.Unmarshal(res.Body, &made) != nil || made.Blob == "" {
			return "", &stopped{text: "PK95 AD hat keine Beitrittsdaten geliefert.", why: noBlob}
		}
		return made.Blob, nil
	}
	if res.Status == http.StatusConflict {
		return "", &stopped{text: said(res), why: accountSet}
	}
	e := &stopped{text: "PK95 AD hat das Computerkonto " + strings.ToUpper(hostname) + " nicht angelegt: " + said(res), why: noBlob, fields: map[string]string{}}
	for field, text := range fieldsOf(res) {
		if field == "name" || field == "dns_hostname" {
			field = "hostname"
		}
		e.fields[field] = text
	}
	return "", e
}

// fieldsOf are the messages of a refusal for single fields.
func fieldsOf(res *apps.Response) map[string]string {
	var body struct {
		Fields map[string]any `json:"fields"`
	}
	json.Unmarshal(res.Body, &body) // without fields the message has to do
	out := map[string]string{}
	for field, text := range body.Fields {
		out[field] = fmt.Sprint(text)
	}
	return out
}

// said is the reason in an answer of PK95 AD.
func said(res *apps.Response) string {
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(res.Body, &body) == nil && body.Error != "" {
		return body.Error
	}
	return fmt.Sprint("HTTP ", res.Status)
}
