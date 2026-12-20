package demo

import "strconv"

// The directory of the domain: OUs, users, groups and computers.

// adOUs are the OUs and containers by path.
var adOUs = []struct {
	path, kind, description string
	block                   bool
}{
	{"", "domain", "", false},
	{"Benutzer", "ou", "Konten der Mitarbeiterinnen und Mitarbeiter", false},
	{"Builtin", "builtin", "", false},
	{"Computer", "ou", "Arbeitsplätze und Notebooks der Mitarbeiter", false},
	{"Computer/Arbeitsplätze", "ou", "Stationäre PCs im Büro", false},
	{"Computer/Notebooks", "ou", "Mobile Geräte, auch im Homeoffice", false},
	{"Computers", "container", "", false},
	{"Domain Controllers", "ou", "", false},
	{"Gruppen", "ou", "Abteilungs- und Berechtigungsgruppen", false},
	{"Server", "ou", "Mitgliedsserver (keine Client-Richtlinien)", true},
	{"Users", "container", "", false},
}

type adFlag uint

const (
	adBuiltin adFlag = 1 << iota
	adDisabled
	adNeverLoggedOn
	adNeverExpires
	adLocked
	adMustChange
	adStaff // has a mailbox and a home directory
)

// adAccounts are the built-in and service accounts.
var adAccounts = []struct {
	username, given, surname, description, display, ou string
	rid                                                int
	flags                                              adFlag
}{
	{"Administrator", "", "", "Built-in account for administering the computer/domain", "Administrator", "Users", 500, adBuiltin},
	{"Guest", "", "", "Built-in account for guest access to the computer/domain", "Guest", "Users", 501, adBuiltin | adDisabled | adNeverLoggedOn},
	{"krbtgt", "", "", "Key Distribution Center Service Account", "krbtgt", "Users", 502, adBuiltin | adDisabled | adNeverLoggedOn},
	{"svc-scanner", "Scanner", "Drucker EG", `Scan-to-Folder des Multifunktionsgeräts drucker-eg (\\srv-file01\Scans)`, "Scanner Drucker EG", "Benutzer", 1109, adNeverExpires},
	{"ext.itservice", "IT-Service", "Nord", "Externer Dienstleister, Fernwartung nur nach Freigabe aktivieren", "IT-Service Nord (extern)", "Benutzer", 1140, adDisabled},
}

// adPeople are the staff accounts in OU Benutzer with their department groups, separated by commas.
var adPeople = []struct{ username, given, surname, description, groups string }{
	{"a.schmidt", "Anna", "Schmidt", "Geschäftsführerin", "Geschäftsführung"},
	{"b.koenig", "Bernd", "König", "Prokurist", "Geschäftsführung"},
	{"m.huber", "Melanie", "Huber", "Assistenz der Geschäftsführung", "Geschäftsführung"},
	{"s.wagner", "Sabine", "Wagner", "Vertriebsleitung", "Vertrieb"},
	{"j.weber", "Jonas", "Weber", "Vertrieb, Key Account", "Vertrieb"},
	{"k.schulz", "Katrin", "Schulz", "Vertrieb Innendienst", "Vertrieb"},
	{"m.meyer", "Markus", "Meyer", "Vertrieb Außendienst Nord", "Vertrieb"},
	{"n.wolf", "Nina", "Wolf", "Vertrieb Innendienst", "Vertrieb"},
	{"s.krueger", "Stefan", "Krüger", "Vertrieb Außendienst Süd", "Vertrieb"},
	{"t.lange", "Tobias", "Lange", "Angebotswesen", "Vertrieb"},
	{"r.bauer", "Ralf", "Bauer", "Vertrieb, ausgeschieden zum 30.09.", ""},
	{"l.fischer", "Lea", "Fischer", "Leitung Buchhaltung", "Buchhaltung"},
	{"j.schaefer", "Julia", "Schäfer", "Lohnbuchhaltung", "Buchhaltung"},
	{"c.braun", "Christina", "Braun", "Kreditorenbuchhaltung", "Buchhaltung"},
	{"s.walter", "Sandra", "Walter", "Debitorenbuchhaltung (Teilzeit)", "Buchhaltung"},
	{"m.hoffmann", "Michael", "Hoffmann", "Leitung Technik", "Technik"},
	{"d.koch", "Daniel", "Koch", "Projektingenieur", "Technik"},
	{"a.hartmann", "Andreas", "Hartmann", "Konstruktion", "Technik"},
	{"j.schmitt", "Jan", "Schmitt", "Konstruktion", "Technik"},
	{"s.werner", "Sebastian", "Werner", "Servicetechniker", "Technik"},
	{"m.klein", "Martin", "Klein", "Servicetechniker", "Technik"},
	{"k.zimmermann", "Kevin", "Zimmermann", "Servicetechniker", "Technik"},
	{"f.schwarz", "Frank", "Schwarz", "Arbeitsvorbereitung", "Technik"},
	{"l.krause", "Lukas", "Krause", "Qualitätssicherung", "Technik"},
	{"p.lehmann", "Patrick", "Lehmann", "Lager und Versand", "Technik"},
	{"t.becker", "Thomas", "Becker", "IT-Administration", "IT-Admins,Group Policy Creator Owners"},
	{"l.richter", "Laura", "Richter", "Empfang und Zentrale", ""},
	{"f.neumann", "Felix", "Neumann", "Auszubildender Fachinformatiker", ""},
	{"e.vogel", "Emily", "Vogel", "Auszubildende Kauffrau für Büromanagement", ""},
}

// adStaffFlags are the accounts of the staff that are not plain.
var adStaffFlags = map[string]adFlag{
	"j.weber": adLocked, "r.bauer": adDisabled, "e.vogel": adMustChange | adNeverLoggedOn,
}

// adGroups are the groups in the order the API lists them: the department groups, the built-in groups
// and the DNS groups.
var adGroups = []struct {
	name        string
	rid         int
	scope       string
	description string
	email       string
	ou          string
	builtin     bool
}{
	{"Geschäftsführung", 1103, "global", "Geschäftsführung und Prokura", "gf@muster.example", "Gruppen", false},
	{"Vertrieb", 1104, "global", "Vertrieb Innen- und Außendienst", "vertrieb@muster.example", "Gruppen", false},
	{"Buchhaltung", 1105, "global", "Finanz- und Lohnbuchhaltung", "buchhaltung@muster.example", "Gruppen", false},
	{"Technik", 1106, "global", "Konstruktion, Service und Lager", "technik@muster.example", "Gruppen", false},
	{"IT-Admins", 1107, "global", "IT-Administration, lokale Adminrechte auf allen Clients", "it@muster.example", "Gruppen", false},
	{"Alle Mitarbeiter", 1108, "global", "Alle Beschäftigten der Muster GmbH", "team@muster.example", "Gruppen", false},
	{"Domain Admins", 512, "global", "Designated administrators of the domain", "", "Users", true},
	{"Domain Users", 513, "global", "All domain users", "", "Users", true},
	{"Domain Guests", 514, "global", "All domain guests", "", "Users", true},
	{"Domain Computers", 515, "global", "All workstations and servers joined to the domain", "", "Users", true},
	{"Domain Controllers", 516, "global", "All domain controllers in the domain", "", "Users", true},
	{"Cert Publishers", 517, "domain_local", "Members of this group are permitted to publish certificates to the directory", "", "Users", true},
	{"Schema Admins", 518, "universal", "Designated administrators of the schema", "", "Users", true},
	{"Enterprise Admins", 519, "universal", "Designated administrators of the enterprise", "", "Users", true},
	{"Group Policy Creator Owners", 520, "global", "Members in this group can modify group policy for the domain", "", "Users", true},
	{"Read-only Domain Controllers", 521, "global", "Members of this group are Read-Only Domain Controllers in the domain", "", "Users", true},
	{"RAS and IAS Servers", 553, "domain_local", "Servers in this group can access remote access properties of users", "", "Users", true},
	{"Allowed RODC Password Replication Group", 571, "domain_local", "Members in this group can have their passwords replicated to all read-only domain controllers in the domain", "", "Users", true},
	{"Denied RODC Password Replication Group", 572, "domain_local", "Members in this group cannot have their passwords replicated to any read-only domain controllers in the domain", "", "Users", true},
	{"Administrators", 544, "builtin_local", "Administrators have complete and unrestricted access to the computer/domain", "", "Builtin", true},
	{"Users", 545, "builtin_local", "Users are prevented from making accidental or intentional system-wide changes", "", "Builtin", true},
	{"Guests", 546, "builtin_local", "Guests have the same access as members of the Users group by default", "", "Builtin", true},
	{"Account Operators", 548, "builtin_local", "Members can administer domain user and group accounts", "", "Builtin", true},
	{"Server Operators", 549, "builtin_local", "Members can administer domain servers", "", "Builtin", true},
	{"Print Operators", 550, "builtin_local", "Members can administer domain printers", "", "Builtin", true},
	{"Backup Operators", 551, "builtin_local", "Backup Operators can override security restrictions for the sole purpose of backing up or restoring files", "", "Builtin", true},
	{"Remote Desktop Users", 555, "builtin_local", "Members in this group are granted the right to logon remotely", "", "Builtin", true},
	{"Event Log Readers", 573, "builtin_local", "Members of this group can read event logs from local machine", "", "Builtin", true},
	{"DnsAdmins", 1101, "domain_local", "DNS Administrators Group", "", "Users", false},
	{"DnsUpdateProxy", 1102, "global", "DNS clients who are permitted to perform dynamic updates on behalf of some other clients (such as DHCP servers).", "", "Users", false},
}

// adMembers are the direct memberships besides the department groups of adPeople: "u:" is a user, "g:" a group.
var adMembers = map[string][]string{
	"Alle Mitarbeiter":                       {"g:Geschäftsführung", "g:Vertrieb", "g:Buchhaltung", "g:Technik", "g:IT-Admins", "u:l.richter", "u:f.neumann", "u:e.vogel"},
	"IT-Admins":                              {"u:ext.itservice"},
	"Domain Admins":                          {"u:Administrator", "g:IT-Admins"},
	"Enterprise Admins":                      {"u:Administrator"},
	"Schema Admins":                          {"u:Administrator"},
	"Group Policy Creator Owners":            {"u:Administrator"},
	"Administrators":                         {"u:Administrator", "g:Domain Admins", "g:Enterprise Admins"},
	"Users":                                  {"g:Domain Users"},
	"Guests":                                 {"u:Guest", "g:Domain Guests"},
	"Remote Desktop Users":                   {"g:IT-Admins"},
	"Event Log Readers":                      {"g:IT-Admins"},
	"Denied RODC Password Replication Group": {"g:Domain Admins", "g:Enterprise Admins", "g:Schema Admins", "g:Group Policy Creator Owners", "g:Domain Controllers", "g:Cert Publishers", "g:Read-only Domain Controllers"},
}

// adComputers are the joined computers.
var adComputers = []struct {
	name, ou, os, osVersion, description, ip string
	rid                                      int
}{
	{"SRV-DC01", "Domain Controllers", "Samba", "4.22.3-Debian", "PK95 AD, Domänencontroller", "192.168.10.10", 1000},
	{"SRV-FILE01", "Server", "Samba", "4.22.3-Debian", "PK95 File", "192.168.10.12", 1150},
	{"PC-EMPFANG", "Computer/Arbeitsplätze", "Windows 11 Pro", "10.0 (26100)", "Empfang, Laura Richter", "192.168.10.101", 1151},
	{"PC-BUCHHALTUNG1", "Computer/Arbeitsplätze", "Windows 11 Pro", "10.0 (26100)", "Buchhaltung, Lea Fischer", "192.168.10.102", 1152},
	{"PC-BUCHHALTUNG2", "Computer/Arbeitsplätze", "Windows 11 Pro", "10.0 (26100)", "Buchhaltung, Julia Schäfer", "192.168.10.103", 1153},
	{"PC-TECHNIK1", "Computer/Arbeitsplätze", "Windows 11 Pro", "10.0 (22631)", "CAD-Arbeitsplatz Konstruktion", "192.168.10.104", 1154},
	{"NB-SCHMIDT", "Computer/Notebooks", "Windows 11 Pro", "10.0 (26100)", "Anna Schmidt", "192.168.10.121", 1155},
	{"NB-WEBER", "Computer/Notebooks", "Windows 11 Pro", "10.0 (26100)", "Jonas Weber", "192.168.10.122", 1156},
	{"NB-WAGNER", "Computer/Notebooks", "Windows 11 Pro", "10.0 (26100)", "Sabine Wagner", "192.168.10.123", 1157},
	{"NB-HOFFMANN", "Computer/Notebooks", "Windows 11 Pro", "10.0 (22631)", "Michael Hoffmann", "192.168.10.124", 1158},
	{"NB-KOCH", "Computer/Notebooks", "Windows 11 Pro", "10.0 (26100)", "Daniel Koch", "192.168.10.125", 1159},
	{"MAC-BECKER", "Computer/Notebooks", "macOS", "15.1", "MacBook Pro, Thomas Becker", "192.168.10.126", 1160},
	{"PC-TECHNIK2", "Computers", "Windows 11 Pro", "10.0 (26100)", "", "192.168.10.105", 1161},
}

// adGroupRID is the RID of a group of the domain, 0 when there is none.
func adGroupRID(name string) int {
	for _, g := range adGroups {
		if g.name == name {
			return g.rid
		}
	}
	return 0
}

type adOU struct {
	id, name, dn, kind, description, path, parentID string
	protected, block                                bool
}

func (o *adOU) data() M {
	return M{"id": o.id, "name": o.name, "dn": o.dn, "type": o.kind, "description": o.description, "path": o.path,
		"parent_id": o.parentID, "protected": o.protected, "block_inheritance": o.block}
}

type adUser struct {
	username, given, surname, description, display, ou string
	rid                                                int
	flags                                              adFlag
	lastLogon                                          int64
	created                                            int // seconds ago
}

func (u *adUser) enabled() bool { return u.flags&adDisabled == 0 }
func (u *adUser) locked() bool  { return u.flags&adLocked != 0 }
func (u *adUser) upn() string   { return u.username + "@" + adRealm }
func (u *adUser) email() string {
	if u.flags&adStaff == 0 {
		return ""
	}
	return u.username + "@muster.example"
}

func (u *adUser) data() M {
	return M{
		"id": adUserID(u.username), "username": u.username, "upn": u.upn(), "display_name": u.display, "given_name": u.given,
		"surname": u.surname, "email": u.email(), "description": u.description, "ou_id": adOUID(u.ou), "ou_path": u.ou,
		"enabled": u.enabled(), "locked": u.locked(), "must_change_password": u.flags&adMustChange != 0,
		"password_never_expires": u.flags&adNeverExpires != 0 || u.username == "Administrator", "expires_at": 0,
		"last_logon": u.lastLogon, "builtin": u.flags&adBuiltin != 0, "protected": u.flags&adBuiltin != 0,
	}
}

type adGroup struct {
	name, description, email, scope, ou string
	rid                                 int
	builtin                             bool
	memberCount                         int
}

func (g *adGroup) sid() string {
	if g.scope == "builtin_local" {
		return "S-1-5-32-" + strconv.Itoa(g.rid)
	}
	return adDomainSID + "-" + strconv.Itoa(g.rid)
}

func (g *adGroup) ref() M {
	return M{"id": adGroupID(g.name), "name": g.name, "scope": g.scope, "type": "security", "builtin": g.builtin}
}

type adComputer struct {
	name, ou, os, osVersion, description string
	rid                                  int
	lastLogon, created                   int64
}

func (c *adComputer) isDC() bool          { return c.ou == "Domain Controllers" }
func (c *adComputer) dnsHostname() string { return adLower(c.name) + "." + adRealm }

func (c *adComputer) data() M {
	return M{
		"id": adComputerID(c.name), "name": c.name, "dns_hostname": c.dnsHostname(), "os": c.os, "os_version": c.osVersion,
		"description": c.description, "enabled": true, "is_dc": c.isDC(), "ou_id": adOUID(c.ou), "ou_path": c.ou,
		"last_logon": c.lastLogon, "created_at": c.created,
	}
}

func (c *adComputer) details() M {
	groups := L{M{"id": adGroupID("Domain Computers"), "name": "Domain Computers"}}
	if c.isDC() {
		groups = L{M{"id": adGroupID("Domain Controllers"), "name": "Domain Controllers"},
			M{"id": adGroupID("Denied RODC Password Replication Group"), "name": "Denied RODC Password Replication Group"}}
	}
	return adMerge(c.data(), M{"dn": "CN=" + c.name + "," + adOUDN(c.ou), "sid": adDomainSID + "-" + strconv.Itoa(c.rid), "groups": groups})
}
