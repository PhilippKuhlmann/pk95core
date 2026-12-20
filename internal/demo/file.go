package demo

import (
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"pk95core/internal/format"
)

const (
	fileVersion = "1.1.0"
	fileGiB     = 1 << 30
	fileTotal   = 2 << 40 // 2 TiB mount point
)

// file is PK95 File: srv-file01, joined to ad.muster.example, with the six shares of the Muster GmbH, their
// snapshots (the real retention: recent, daily, weekly), the SMB sessions of the office and their open
// files. Times are Unix milliseconds like the app's.
type file struct{}

var fileServer = M{
	"hostname": adFileServer, "fqdn": adFileServer + "." + adRealm, "netbios_name": "SRV-FILE01", "ip": "192.168.10.12",
	"realm": adRealm, "workgroup": adNetBIOS, "dc": M{"hostname": adDCHost, "ip": adDCIP},
}

// fileShare is a share: its permissions (group, access), soft quota and size in GiB, files, recycle bin in GiB,
// snapshot times (none = off), snapshots to keep (recent, daily, weekly) and days the recycle bin keeps files.
type fileShare struct {
	name, description string
	permissions       [][2]string
	quota             int
	used              float64
	files             int
	recycle           float64
	times             []string
	keep              [3]int
	recycleDays       int
}

var fileShares = []fileShare{
	{"Allgemein", "Vorlagen, Formulare und Telefonliste für alle", [][2]string{{"Alle Mitarbeiter", "change"}, {"IT-Admins", "full"}}, 100, 38.4, 21480, 1.2,
		[]string{"07:00", "12:00", "17:00"}, [3]int{12, 14, 8}, 30},
	{"Buchhaltung", "Rechnungen, Belege und Jahresabschlüsse", [][2]string{{"Buchhaltung", "change"}, {"Geschäftsführung", "read"}}, 100, 93.1, 81234, 2.6,
		[]string{"07:00", "12:00", "17:00"}, [3]int{12, 14, 8}, 60},
	{"Vertrieb", "Angebote, Kundenprojekte und Präsentationen", [][2]string{{"Vertrieb", "change"}, {"Geschäftsführung", "read"}}, 250, 126.7, 44312, 3.4,
		[]string{"07:00", "12:00", "17:00"}, [3]int{12, 14, 8}, 30},
	{"Technik", "CAD-Zeichnungen, Projektordner und Prüfprotokolle", [][2]string{{"Technik", "change"}, {"Geschäftsführung", "read"}, {"IT-Admins", "full"}}, 500, 312.5, 158902, 9.8,
		[]string{"07:00", "12:00", "17:00"}, [3]int{12, 14, 8}, 30},
	{"Scans", "Eingang der Scanner drucker-eg und drucker-og", [][2]string{{"Alle Mitarbeiter", "change"}}, 0, 14.2, 6120, 0.4,
		nil, [3]int{12, 14, 8}, 14},
	{"Home", `Persönliche Ablage, verbunden als \\srv-file01\home\%USERNAME%`, [][2]string{{"Alle Mitarbeiter", "change"}}, 0, 187.3, 96410, 3.9,
		[]string{"12:30"}, [3]int{5, 14, 8}, 30},
}

// fileSession is an SMB session: the user, the computer and its address, the shares in use, the minutes since
// it connected, the protocol and whether it is encrypted.
type fileSession struct {
	user, host, ip string
	shares         []string
	minutes        int
	protocol       string
	encrypted      bool
}

var fileSessions = []fileSession{
	{"l.fischer", "PC-BUCHHALTUNG1", "192.168.10.131", []string{"Buchhaltung", "Allgemein", "Home"}, 212, "SMB3_11", true},
	{"j.schaefer", "PC-BUCHHALTUNG2", "192.168.10.132", []string{"Buchhaltung", "Home"}, 198, "SMB3_11", true},
	{"a.schmidt", "NB-SCHMIDT", "192.168.10.121", []string{"Vertrieb", "Allgemein", "Home"}, 143, "SMB3_11", true},
	{"s.wagner", "NB-WAGNER", "192.168.10.124", []string{"Vertrieb", "Allgemein", "Home"}, 187, "SMB3_11", true},
	{"m.hoffmann", "NB-HOFFMANN", "192.168.10.125", []string{"Technik", "Home"}, 229, "SMB3_11", true},
	{"d.koch", "NB-KOCH", "192.168.10.126", []string{"Technik", "Allgemein", "Home"}, 176, "SMB3_11", true},
	{"f.neumann", "PC-TECHNIK1", "192.168.10.135", []string{"Technik", "Allgemein"}, 164, "SMB3_02", false},
	{"t.becker", "MAC-BECKER", "192.168.10.140", []string{"Technik", "Allgemein", "Home"}, 96, "SMB3_11", true},
	{"l.richter", "PC-EMPFANG", "192.168.10.110", []string{"Allgemein", "Scans"}, 241, "SMB3_11", true},
}

var fileOpenFiles = []struct {
	share, path, user, mode, oplock string
	minutes                         int
}{
	{"Buchhaltung", "2026/Rechnungseingang/Dezember/RE-2026-1187.pdf", "l.fischer", "read", "none", 4},
	{"Buchhaltung", "Lohn/2026/Lohnjournal_11-2026.xlsx", "l.fischer", "write", "batch", 37},
	{"Buchhaltung", "Jahresabschluss/2025/Bilanz_2025_Entwurf.xlsx", "j.schaefer", "write", "batch", 58},
	{"Vertrieb", "Präsentationen/Produktvorstellung_2027.pptx", "a.schmidt", "read", "level2", 21},
	{"Vertrieb", "Angebote/2026/ANG-2026-0412_Stadtwerke_Musterstadt.docx", "s.wagner", "write", "batch", 12},
	{"Vertrieb", "Kunden/Musterbau AG/Rahmenvertrag_2027.pdf", "s.wagner", "read", "none", 46},
	{"Technik", "Projekte/P-2611_Hallenneubau/Zeichnungen/Grundriss_EG_rev3.dwg", "m.hoffmann", "write", "exclusive", 74},
	{"Technik", "Prüfprotokolle/2026/PP-2026-118.pdf", "d.koch", "read", "none", 9},
	{"Technik", "Projekte/P-2604_Lüftung/Stückliste.xlsx", "f.neumann", "write", "batch", 31},
	{"Allgemein", "IT/Anleitungen/VPN_einrichten.pdf", "t.becker", "read", "none", 15},
	{"Allgemein", "Telefonliste.xlsx", "l.richter", "read", "level2", 63},
	{"Allgemein", "Urlaubsplanung_2027.xlsx", "d.koch", "write", "batch", 18},
	{"Scans", "2026-12/Scan_Posteingang_0834.pdf", "l.richter", "read", "none", 6},
	{"Home", "a.schmidt/Notizen/Strategie_2027.docx", "a.schmidt", "write", "batch", 27},
}

const fileMacOSNotice = "Die macOS-Unterstützung gilt für neue Verbindungen. Bereits verbundene Macs behalten das bisherige Verhalten, bis sie die Freigabe trennen und neu verbinden."

var fileSharePath = regexp.MustCompile(`^/api/shares/([^/]+)(/.*)?$`)

func (file) Manifest() M {
	return M{
		"id": "file", "name": "PK95 File", "version": fileVersion, "protocol": 1, "icon": "box",
		"menu": L{
			M{"key": "server", "label": "Dateiserver", "icon": "server"},
			M{"key": "shares", "label": "Freigaben", "icon": "box"},
			M{"key": "sessions", "label": "Sitzungen", "icon": "user"},
		},
		"capabilities": L{"events", "backup"},
		"events":       L{},
	}
}

func (file) Get(r *Request) any {
	if m := fileSharePath.FindStringSubmatch(r.Path); m != nil {
		share := fileFind(m[1])
		switch {
		case share == nil:
			return nil
		case m[2] == "":
			return fileShareData(r, *share)
		case m[2] == "/snapshots":
			return M{"items": fileSnapshotList(r, share.name), "backend": "rsync"}
		}
		return nil
	}
	switch r.Path {
	case "/api/setup":
		return fileSetup(r)
	case "/api/setup/ip-check":
		return fileIPCheck(r.Query.Get("ip"))
	case "/api/status":
		return fileStatus(r)
	case "/api/dashboard":
		return fileDashboard(r)
	case "/api/shares":
		items := fileShareList(r)
		return M{"items": items, "total": len(items)}
	case "/api/sessions":
		items := fileSessionList(r)
		return M{"items": items, "total": len(items)}
	case "/api/open-files":
		items := fileOpenFileList(r, r.Query.Get("share"))
		return M{"items": items, "total": len(items)}
	case "/api/settings":
		return fileSettings()
	case "/api/orphans", "/api/jobs":
		return M{"items": L{}}
	}
	return nil
}

func (file) Write(r *Request) any {
	path, body := r.Path, r.Body
	job := func(kind string) Answer {
		return Answer{Status: http.StatusAccepted, Body: M{"job": M{"id": adMD5(kind + path)[:12], "kind": kind, "state": "queued"}}}
	}
	switch {
	case path == "/api/settings" && r.Method == http.MethodPut:
		settings := fileSettings()
		updated := adMerge(settings, nil)
		for key := range settings {
			if v, ok := body[key]; ok {
				updated[key] = v
			}
		}
		notice := ""
		if v, ok := body["macos"]; ok && adTruthy(v) != adTruthy(settings["macos"]) {
			notice = fileMacOSNotice
		}
		updated["notice"] = notice
		return updated
	case path == "/api/setup" && r.Method == http.MethodPost:
		return Answer{Status: http.StatusConflict, Body: M{"error": "Der Dateiserver ist bereits eingerichtet."}}
	case path == "/api/join" && r.Method == http.MethodPost:
		return Answer{Status: http.StatusAccepted, Body: M{"state": "joining"}}
	case path == "/api/shares" && r.Method == http.MethodPost:
		name := adTrim(adString(body["name"]))
		if fileFind(name) != nil {
			return Answer{Status: http.StatusUnprocessableEntity, Body: M{"error": "Bitte Eingaben prüfen.",
				"fields": M{"name": "Eine Freigabe mit diesem Namen gibt es bereits."}}}
		}
		fresh := fileShareData(r, fileShare{name: name, times: []string{"07:00", "12:00", "17:00"}, keep: [3]int{12, 14, 8}, recycleDays: 30})
		for key, v := range body {
			if key != "permissions" && key != "adopt" {
				fresh[key] = v
			}
		}
		fresh["status"] = "ok"
		return created(fresh)
	}
	if m := fileSharePath.FindStringSubmatch(path); m != nil {
		found := fileFind(m[1])
		if found == nil {
			return nil
		}
		share, rest := fileShareData(r, *found), m[2]
		replaced := func(without ...string) M {
			out := adMerge(share, nil)
			for key, v := range body {
				if !slices.Contains(without, key) {
					out[key] = v
				}
			}
			return out
		}
		switch {
		case rest == "/permissions" && adTruthy(body["propagate"]):
			return job("permissions")
		case rest == "/permissions":
			return adMerge(share, M{"permissions": adArray(body["permissions"])})
		case rest == "/snapshots" && r.Method == http.MethodPost:
			return job("snapshot")
		case strings.HasPrefix(rest, "/snapshots/") && r.Method == http.MethodDelete:
			return job("snapshot_delete")
		case rest == "" && r.Method == http.MethodPut:
			return replaced("name")
		case rest == "" && r.Method == http.MethodDelete:
			return noContent
		}
		return M{"ok": true}
	}
	if strings.HasPrefix(path, "/api/sessions/") && r.Method == http.MethodDelete {
		return noContent
	}
	return M{"ok": true}
}

// ---- server -------------------------------------------------------------------------------

func fileSetup(r *Request) M {
	joined := adMS(r, 47*86400+3*3600)
	return M{
		"state": "ready", "error": "",
		"log":        L{"Datenordner geprüft (zfs, 2 TB)", "Adresse 192.168.10.12 auf eth0 eingerichtet", "Offline-Beitritt zu ad.muster.example", "winbind verbunden", "Fertig"},
		"started_at": joined - 34000, "finished_at": joined,
		"defaults": M{"hostname": adFileServer, "ip": "192.168.10.12", "ip_source": "probe", "interface": "eth0", "subnet": "192.168.10.0/24",
			"host_ips": L{"192.168.10.5"}},
		"storage": M{"path": "/srv/files", "fs_type": "zfs", "total_bytes": fileTotal, "free_bytes": fileStorage(r)["free_bytes"],
			"on_system_disk": false, "xattr": true, "hardlinks": true, "reflink": false, "problems": L{}, "warnings": L{}},
		"server": fileServer,
	}
}

func fileIPCheck(ip string) M {
	taken := map[string]string{"192.168.10.1": "b0:f2:08:4c:1a:01", "192.168.10.5": "bc:24:11:4a:1c:05", "192.168.10.10": "bc:24:11:7e:20:0a",
		"192.168.10.12": "bc:24:11:5d:93:0c", "192.168.10.20": "00:11:32:7b:4c:20", "192.168.10.40": "00:80:77:3e:91:40"}
	mac, used := taken[ip]
	message := ""
	if used {
		message = fmt.Sprintf("Die Adresse %s ist im Netz bereits vergeben (MAC %s).", ip, mac)
	}
	return M{"ip": ip, "ok": !used, "message": message}
}

func fileStatus(r *Request) M {
	checked := adMS(r, newRandom("file.trust").Int(20, 280))
	service := func(pid int) M { return M{"state": "running", "pid": pid, "restarts": 0, "last_exit": ""} }
	return M{
		"version": fileVersion, "core_mode": true, "state": "ready", "started_at": adMS(r, 11*86400+4*3600),
		"smbd": service(214), "winbindd": service(198),
		"trust": M{"ok": true, "checked_at": checked, "message": ""},
		"ip":    M{"address": fileServer["ip"], "mode": "managed", "interface": "eth0", "present": true, "conflict": false},
		"idmap": M{"backend": "rid", "range": L{10000, 64999}, "max_rid": 54999, "next_rid": 1187, "percent": 2, "checked_at": checked, "warning": ""},
		"server": M{"hostname": fileServer["hostname"], "fqdn": fileServer["fqdn"], "realm": adRealm, "workgroup": adNetBIOS,
			"dc": adDCHost + "." + adRealm},
	}
}

func fileDashboard(r *Request) M {
	var last int64
	next, count := int64(math.MaxInt64), 0
	for _, s := range fileShares {
		if s.times == nil {
			continue
		}
		count += len(fileSnapshotList(r, s.name))
		// the last weekday slot: on a weekend or early on a Monday it lies up to three days back
		last = max(last, fileSlots(r, s.times, 3)[0].UnixMilli())
		next = min(next, fileNextSlot(r, s.times).UnixMilli())
	}
	warnings := L{}
	for _, s := range fileShares {
		if status := fileStatusOf(s); status != "ok" {
			pct := fileUsed(s) * 100 / (int64(s.quota) * fileGiB)
			warnings = append(warnings, M{"level": "warning", "code": "soft_quota",
				"message": fmt.Sprintf("Freigabe „%s“: %d %% des Kontingents belegt.", s.name, pct)})
		}
	}
	return M{
		"shares": len(fileShares), "sessions": len(fileSessions), "open_files": len(fileOpenFiles), "storage": fileStorage(r),
		"snapshots": M{"last_run_at": last, "last_ok": true, "next_run_at": next, "failed_shares": L{}, "count": count},
		"warnings":  warnings,
	}
}

func fileStorage(r *Request) M {
	var shares, snapshots, recycle int64
	for _, s := range fileShares {
		shares += fileUsed(s)
		snapshots += fileSnapshotBytes(r, s.name)
		recycle += int64(math.Round(s.recycle * fileGiB))
	}
	spare := 6.8 * fileGiB // the system and the rest, not in a share
	used := shares + snapshots + recycle + int64(spare)
	free := fileTotal - used
	return M{"total_bytes": fileTotal, "used_bytes": used, "free_bytes": free, "free_percent": free * 100 / fileTotal,
		"share_bytes": shares, "snapshot_bytes": snapshots, "recycle_bytes": recycle, "scanned_at": fileScannedAt(r)}
}

func fileSettings() M {
	return M{"scan_interval_minutes": 60, "disk_warn_percent": 20, "disk_critical_percent": 10, "snapshot_min_free_percent": 15,
		"smb_encryption": "desired", "min_protocol": "SMB3_00", "macos": true}
}

// fileScannedAt is the hourly usage scan: at the last full hour.
func fileScannedAt(r *Request) int64 { return r.Now.Truncate(time.Hour).UnixMilli() }

// ---- shares -------------------------------------------------------------------------------

// fileFind is the share of a name, upper and lower case alike as in Samba.
func fileFind(name string) *fileShare {
	for i, s := range fileShares {
		if adCompare(s.name, name) == 0 {
			return &fileShares[i]
		}
	}
	return nil
}

func fileShareList(r *Request) L {
	out := L{}
	for _, s := range fileShares {
		out = append(out, fileShareData(r, s))
	}
	return out
}

func fileUsed(s fileShare) int64 { return int64(math.Round(s.used * fileGiB)) }

func fileStatusOf(s fileShare) string {
	used, quota := fileUsed(s), int64(s.quota)*fileGiB
	switch {
	case quota > 0 && used >= quota:
		return "soft_quota_exceeded"
	case quota > 0 && used*100 >= quota*90:
		return "soft_quota_warning"
	}
	return "ok"
}

func fileShareData(r *Request, s fileShare) M {
	used := fileUsed(s)
	permissions := L{}
	for _, p := range s.permissions {
		permissions = append(permissions, M{"sid": adDomainSID + "-" + fmt.Sprint(adGroupRID(p[0])), "name": adNetBIOS + `\` + p[0], "type": "group", "access": p[1]})
	}
	times := s.times
	if times == nil {
		times = []string{"07:00", "12:00", "17:00"}
	}
	maxFile := 0
	if s.name == "Technik" {
		maxFile = 2048
	}
	index := slices.IndexFunc(fileShares, func(o fileShare) bool { return o.name == s.name })
	return M{
		"name": s.name, "description": s.description, "enabled": true, "hidden": strings.HasSuffix(s.name, "$"), "path": "shares/" + s.name,
		"unc": `\\` + fileServer["fqdn"].(string) + `\` + s.name, "unc_short": `\\` + fileServer["netbios_name"].(string) + `\` + s.name,
		"permissions": permissions,
		"fixed_permissions": L{
			M{"sid": adDomainSID + "-512", "name": adNetBIOS + `\Domain Admins`, "type": "group", "access": "full"},
			M{"sid": "S-1-5-18", "name": `NT AUTHORITY\SYSTEM`, "type": "well_known", "access": "full"},
		},
		"abe":     true,
		"recycle": M{"enabled": true, "keep_days": s.recycleDays, "max_file_mb": maxFile, "exclude": L{"*.tmp", "~$*", "*.~*"}},
		"snapshots": M{"enabled": s.times != nil, "schedule": M{"times": times, "weekdays": fileWeekdays},
			"keep": M{"recent": s.keep[0], "daily": s.keep[1], "weekly": s.keep[2]}, "estimate_bytes": int64(math.Round(float64(used) * 0.6))},
		"soft_quota": M{"size_bytes": int64(s.quota) * fileGiB, "warn_percent": 90, "lock_when_exceeded": false},
		"usage": M{"bytes": used, "files": s.files, "recycle_bytes": int64(math.Round(s.recycle * fileGiB)), "snapshot_bytes": fileSnapshotBytes(r, s.name),
			"scanned_at": fileScannedAt(r)},
		"status":     fileStatusOf(s),
		"created_at": adMS(r, 47*86400-max(index, 0)*1800),
	}
}

var fileWeekdays = L{1, 2, 3, 4, 5}

// ---- snapshots ----------------------------------------------------------------------------

type fileSnapshot struct {
	id          string
	at          time.Time
	manual      bool
	files       int
	uniqueBytes int64
	duration    int
	keptBy      []string
}

func fileSnapshotBytes(r *Request, name string) int64 {
	var sum int64
	for _, s := range fileSnapshots(r, name) {
		sum += s.uniqueBytes
	}
	return sum
}

func fileSnapshotList(r *Request, name string) L {
	out := L{}
	for _, s := range fileSnapshots(r, name) {
		out = append(out, M{"id": s.id, "created_at": s.at.UnixMilli(), "manual": s.manual, "files": s.files, "unique_bytes": s.uniqueBytes,
			"duration_ms": s.duration, "kept_by": s.keptBy})
	}
	return out
}

// fileSnapshots are the snapshots of a share as the retention keeps them: the last N, the newest of each of the
// last days and of the last weeks (and one taken by hand in Technik). Newest first.
func fileSnapshots(r *Request, name string) []fileSnapshot {
	share := slices.IndexFunc(fileShares, func(s fileShare) bool { return s.name == name })
	if share < 0 || fileShares[share].times == nil {
		return nil
	}
	s := fileShares[share]
	slots := fileSlots(r, s.times, 70)
	if name == "Technik" {
		// "Jetzt sichern" before a big drawing revision two days ago
		now := r.Now.In(format.Zone)
		slots = append(slots, time.Date(now.Year(), now.Month(), now.Day()-2, 15, 42, 7, 0, format.Zone))
		slices.SortStableFunc(slots, func(a, b time.Time) int { return b.Compare(a) })
	}

	var out []fileSnapshot
	days, weeks := map[string]bool{}, map[string]bool{}
	for i, at := range slots {
		var keptBy []string
		if i < s.keep[0] {
			keptBy = append(keptBy, "recent")
		}
		if day := at.Format("2006-01-02"); !days[day] && len(days) < s.keep[1] {
			days[day] = true
			keptBy = append(keptBy, "daily")
		}
		year, week := at.ISOWeek()
		if key := fmt.Sprint(year, "-", week); !weeks[key] && len(weeks) < s.keep[2] {
			weeks[key] = true
			keptBy = append(keptBy, "weekly")
		}
		if keptBy == nil {
			continue
		}
		id := "@GMT-" + at.UTC().Format("2006.01.02-15.04.05")
		rng := newRandom("file.snapshot." + name + id)
		files := max(0, s.files-len(out)*rng.Int(4, 38))
		uniqueBytes := int64(s.used * fileGiB * float64(rng.Int(8, 55)) / 10000)
		out = append(out, fileSnapshot{id: id, at: at, manual: at.Second() == 7, files: files, uniqueBytes: uniqueBytes,
			duration: rng.Int(9000, 95000), keptBy: keptBy})
	}
	return out
}

// fileSlots are the scheduled snapshot times (local time, Monday to Friday) before now, newest first.
func fileSlots(r *Request, times []string, days int) []time.Time {
	now := r.Now.In(format.Zone)
	var out []time.Time
	for d := 0; d <= days; d++ {
		year, month, day := now.Year(), now.Month(), now.Day()-d
		if !fileWorkday(time.Date(year, month, day, 12, 0, 0, 0, format.Zone)) {
			continue
		}
		for _, t := range slices.Backward(times) {
			if at := fileAt(year, month, day, t); at.Before(now) {
				out = append(out, at)
			}
		}
	}
	return out
}

func fileNextSlot(r *Request, times []string) time.Time {
	now := r.Now.In(format.Zone)
	for d := 0; d <= 7; d++ {
		year, month, day := now.Year(), now.Month(), now.Day()+d
		if !fileWorkday(time.Date(year, month, day, 12, 0, 0, 0, format.Zone)) {
			continue
		}
		for _, t := range times {
			if at := fileAt(year, month, day, t); at.After(now) {
				return at
			}
		}
	}
	return now.AddDate(0, 0, 1)
}

func fileWorkday(t time.Time) bool { return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday }

func fileAt(year int, month time.Month, day int, hhmm string) time.Time {
	var h, m int
	fmt.Sscanf(hhmm, "%d:%d", &h, &m)
	return time.Date(year, month, day, h, m, 0, 0, format.Zone)
}

// ---- sessions -----------------------------------------------------------------------------

func fileSessionID(user string) string {
	i := slices.IndexFunc(fileSessions, func(s fileSession) bool { return s.user == user })
	return fmt.Sprint(41000 + max(i, 0)*113)
}

func fileSessionList(r *Request) L {
	out := L{}
	for i, s := range fileSessions {
		shares := slices.Clone(s.shares)
		open := 0
		for _, f := range fileOpenFiles {
			if f.user == s.user {
				open++
				if !slices.Contains(shares, f.share) {
					shares = append(shares, f.share)
				}
			}
		}
		out = append(out, M{
			"id": fileSessionID(s.user), "pid": 3100 + 47*i, "user": adNetBIOS + `\` + s.user, "machine": s.ip, "hostname": s.host,
			"protocol": s.protocol, "encrypted": s.encrypted, "signed": true, "connected_at": adMS(r, s.minutes*60+17),
			"shares": shares, "open_files": open,
		})
	}
	return out
}

func fileOpenFileList(r *Request, share string) L {
	out := L{}
	for _, f := range fileOpenFiles {
		if share != "" && adCompare(share, f.share) != 0 {
			continue
		}
		out = append(out, M{"share": f.share, "path": f.path, "user": adNetBIOS + `\` + f.user, "session_id": fileSessionID(f.user),
			"mode": f.mode, "oplock": f.oplock, "opened_at": adMS(r, f.minutes*60+31)})
	}
	return out
}
