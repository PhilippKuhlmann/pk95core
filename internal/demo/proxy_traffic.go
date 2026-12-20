package demo

import (
	"crypto/md5"
	"encoding/hex"
	"hash/crc32"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pk95core/internal/format"
)

const (
	proxyPublicIP = "198.51.100.24" // the office: requests "directly on the IP" use it as host
	proxyIDBase   = 29_000_000      // the access log numbers its rows from this minute on, 256 per minute
)

// proxyRate is the number of requests per second by local hour on a working day.
var proxyRate = [24]float64{0.16, 0.14, 0.13, 0.13, 0.14, 0.18, 0.35, 0.85, 1.55, 1.7, 1.65, 1.55, 1.15, 1.45, 1.6, 1.5, 1.25, 0.85, 0.55, 0.45, 0.4, 0.32, 0.24, 0.19}

// proxyRoute is what one kind of visitor requests: how often, and what the answer looks like.
type proxyRoute struct {
	weight       int
	method, path string
	status       int
	bytes        int
	page         bool
	ms           int
	in           int // bytes sent, 0 = a few hundred
}

// proxyPeer is a sender of requests.
type proxyPeer struct{ ip, country, user, ua string }

const (
	proxyChrome  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
	proxyEdge    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0"
	proxyFirefox = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:146.0) Gecko/20100101 Firefox/146.0"
	proxySafari  = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Safari/605.1.15"
	proxyIPhone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1"
	proxyAndroid = "Mozilla/5.0 (Linux; Android 16; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.7499.52 Mobile Safari/537.36"
)

// proxyLAN are the office computers (the addresses of PK95 DNS), proxyRemote the employees outside it.
var proxyLAN = []proxyPeer{
	{"192.168.10.101", "LAN", "a.schmidt", proxyChrome},
	{"192.168.10.102", "LAN", "j.weber", proxyFirefox},
	{"192.168.10.103", "LAN", "s.wagner", proxyChrome},
	{"192.168.10.104", "LAN", "m.hoffmann", proxyFirefox},
	{"192.168.10.105", "LAN", "d.koch", proxyFirefox},
	{"192.168.10.110", "LAN", "l.richter", proxyEdge},
	{"192.168.10.111", "LAN", "l.fischer", proxyEdge},
	{"192.168.10.112", "LAN", "j.schaefer", proxyChrome},
	{"192.168.10.113", "LAN", "f.neumann", proxyChrome},
	{"192.168.10.114", "LAN", "t.becker", proxySafari},
	{"192.168.10.150", "LAN", "a.schmidt", proxyIPhone},
	{"192.168.10.151", "LAN", "j.weber", proxyIPhone},
	{"192.168.10.153", "LAN", "s.wagner", proxyIPhone},
	{"192.168.10.152", "LAN", "t.becker", proxyAndroid},
}
var proxyRemote = []proxyPeer{
	{"198.51.100.41", "DE", "a.schmidt", proxyChrome},
	{"198.51.100.57", "DE", "s.wagner", proxyIPhone},
	{"198.51.100.63", "DE", "j.weber", proxyAndroid},
	{"198.51.100.78", "DE", "t.becker", proxySafari},
	{"198.51.100.85", "DE", "m.hoffmann", proxyFirefox},
	{"198.51.100.92", "DE", "d.koch", proxyFirefox},
	{"2001:db8:7a3c:4e00::1f", "DE", "m.hoffmann", proxyIPhone},
	{"198.51.100.117", "DE", "l.fischer", proxyEdge},
	{"192.0.2.140", "AT", "s.wagner", proxyIPhone},
	{"192.0.2.151", "CH", "a.schmidt", proxyIPhone},
	{"192.0.2.163", "NL", "t.becker", proxySafari},
}

// proxyCountries are those of the visitors of share links and the status page, from 192.0.2.20 on.
var proxyCountries = []string{"DE", "DE", "DE", "DE", "DE", "DE", "AT", "CH", "DE", "FR", "NL", "DE", "GB", "DE", "PL", "IT", "DE", "ES", "DK", "US", "DE", "SE", "BE", "DE", "CZ"}

// proxyBots are search engines and AI crawlers.
var proxyBots = []proxyPeer{
	{"192.0.2.201", "US", "", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"},
	{"192.0.2.205", "US", "", "Mozilla/5.0 (compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm)"},
	{"192.0.2.210", "US", "", "Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; GPTBot/1.2; +https://openai.com/gptbot)"},
	{"192.0.2.215", "SG", "", "Mozilla/5.0 (compatible; AhrefsBot/7.0; +http://ahrefs.com/robot/)"},
	{"192.0.2.220", "US", "", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15 (Applebot/0.1; +http://www.apple.com/go/applebot)"},
}

// proxyScanners are scanners and attackers; China and Russia are blocked by the country rule.
var proxyScanners = []proxyPeer{
	{"203.0.113.9", "VN", "", "Mozilla/5.0 (Windows NT 6.1; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/58.0.3029.110 Safari/537.36"},
	{"203.0.113.17", "US", "", "Mozilla/5.0 zgrab/0.x"},
	{"203.0.113.28", "NL", "", "Mozilla/5.0 (compatible; CensysInspect/1.1; +https://about.censys.io/)"},
	{"203.0.113.41", "BR", "", "python-requests/2.32.5"},
	{"203.0.113.53", "IN", "", "curl/8.17.0"},
	{"203.0.113.66", "US", "", "Nuclei - Open-source project (github.com/projectdiscovery/nuclei)"},
	{"203.0.113.77", "NL", "", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"},
	{"203.0.113.88", "FR", "", "Go-http-client/1.1"},
	{"203.0.113.102", "GB", "", "Mozilla/5.0 (X11; Linux x86_64; rv:115.0) Gecko/20100101 Firefox/115.0"},
	{"203.0.113.119", "UA", "", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36"},
	{"203.0.113.150", "SG", "", "masscan/1.3 (https://github.com/robertdavidgraham/masscan)"},
	{"203.0.113.212", "BR", "", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/116.0.0.0 Safari/537.36"},
	{"192.0.2.188", "US", "", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/119.0.0.0 Safari/537.36"},
	{"192.0.2.41", "IN", "", "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36"},
}

var proxySyncUA = []string{
	"Mozilla/5.0 (Windows) mirall/4.0.3 (Nextcloud, windows-10.0.26100 ClientArchitecture: x86_64 OsArchitecture: x86_64)",
	"Mozilla/5.0 (Android) Nextcloud-android/32.0.1",
	"Mozilla/5.0 (iOS) Nextcloud-iOS/7.1.2",
	"Mozilla/5.0 (Macintosh) mirall/4.0.3 (Nextcloud, macos-26.1 ClientArchitecture: arm64 OsArchitecture: arm64)",
}

var (
	// proxyRedirected are the hosts that http:// is sent to https from
	proxyRedirected = []string{"nextcloud.muster.example", "wiki.muster.example", "status.muster.example", "vault.muster.example"}
	proxyVisitorUA  = []string{proxyChrome, proxyChrome, proxySafari, proxyIPhone, proxyAndroid, proxyEdge, proxyFirefox}
	proxyTokens     = []string{"kR7mXq2Lp9sAbC4", "Tz3fWn8YbQe6Hj1", "pL5dVc9MsKa2Rx7", "Ge4hNt7ZuWq3Fy8"}
	proxyIcons      = []string{"github.com", "microsoft.com", "telekom.de", "ionos.de", "paypal.com", "amazon.de"}
)

// proxyRoutes are the requests by Host header or kind of sender.
var proxyRoutes = map[string][]proxyRoute{
	"nextcloud.muster.example": {
		{10, "GET", "/apps/files/", 200, 46000, true, 140, 0}, {4, "GET", "/apps/dashboard/", 200, 39000, true, 160, 0},
		{3, "GET", "/apps/calendar/", 200, 33000, true, 120, 0}, {2, "GET", "/apps/spreed/", 200, 31000, true, 130, 0},
		{2, "GET", "/apps/files/?dir=/Vertrieb/Angebote%202026", 200, 47000, true, 150, 0}, {2, "GET", "/apps/files/?dir=/Buchhaltung/Rechnungen", 200, 47000, true, 150, 0},
		{1, "GET", "/login", 200, 14500, true, 60, 0}, {1, "POST", "/login", 303, 0, false, 380, 900},
		{14, "GET", "/ocs/v2.php/apps/notifications/api/v2/notifications?format=json", 200, 900, false, 35, 0}, {8, "PUT", "/ocs/v2.php/apps/user_status/api/v1/heartbeat?format=json", 200, 420, false, 30, 60},
		{10, "GET", "/dist/core-common.js?v=8f2b4c1e", 304, 0, false, 3, 0}, {6, "GET", "/apps/theming/image/logo?v=12", 304, 0, false, 4, 0},
		{6, "PROPFIND", "/remote.php/dav/files/{user}/", 207, 8500, false, 60, 0}, {3, "GET", "/remote.php/dav/files/{user}/Allgemein/Preisliste%202026.xlsx", 200, 420000, false, 90, 0},
		{2, "PUT", "/remote.php/dav/files/{user}/Scans/Scan_{n}.pdf", 201, 0, false, 240, 850000}, {2, "GET", "/apps/richdocuments/index?fileId={n}", 200, 52000, true, 210, 0},
		{3, "GET", "/core/preview?fileId={n}&x=250&y=250", 200, 18000, false, 70, 0},
	},
	"nextcloud-sync": {
		{10, "PROPFIND", "/remote.php/dav/files/{user}/", 207, 6200, false, 55, 0}, {8, "GET", "/ocs/v2.php/apps/notifications/api/v2/notifications?format=json", 200, 900, false, 30, 0},
		{5, "GET", "/status.php", 200, 180, false, 8, 0}, {4, "GET", "/ocs/v1.php/cloud/capabilities?format=json", 200, 6400, false, 25, 0},
		{3, "GET", "/remote.php/dav/files/{user}/Vertrieb/Kundenliste.xlsx", 200, 240000, false, 80, 0}, {2, "PUT", "/remote.php/dav/files/{user}/Dokumente/Notizen.md", 201, 0, false, 90, 4200},
		{2, "PROPFIND", "/remote.php/dav/files/{user}/Technik/", 207, 14000, false, 70, 0}, {1, "MOVE", "/remote.php/dav/uploads/{user}/{n}/.file", 201, 0, false, 180, 0},
	},
	"nextcloud-share": {
		{6, "GET", "/index.php/s/{token}", 200, 28000, true, 120, 0}, {3, "GET", "/index.php/s/{token}/download", 200, 6800000, false, 900, 0},
		{4, "GET", "/dist/core-common.js?v=8f2b4c1e", 200, 410000, false, 6, 0}, {2, "GET", "/index.php/s/{token}/preview", 200, 64000, false, 80, 0},
	},
	"vault.muster.example": {
		{5, "GET", "/", 200, 9100, true, 18, 0}, {10, "GET", "/api/sync?excludeDomains=true", 200, 64000, false, 45, 0},
		{6, "GET", "/api/accounts/revision-date", 200, 13, false, 6, 0}, {3, "POST", "/identity/connect/token", 200, 2400, false, 320, 700},
		{4, "GET", "/icons/{icon}/icon.png", 200, 3200, false, 25, 0}, {3, "GET", "/app/main.{hash}.js", 304, 0, false, 3, 0},
	},
	"vault-app": {
		{10, "GET", "/api/sync?excludeDomains=true", 200, 64000, false, 45, 0}, {6, "GET", "/api/accounts/revision-date", 200, 13, false, 6, 0},
		{2, "POST", "/identity/connect/token", 200, 2400, false, 310, 700}, {3, "GET", "/api/config", 200, 1800, false, 9, 0},
	},
	"git.muster.example": {
		{6, "GET", "/muster/website", 200, 38000, true, 90, 0}, {5, "GET", "/muster/infrastruktur/src/branch/main/ansible", 200, 34000, true, 110, 0},
		{3, "GET", "/muster/infrastruktur/pulls", 200, 29000, true, 95, 0}, {3, "GET", "/muster/website/commits/branch/main", 200, 41000, true, 120, 0},
		{2, "GET", "/user/login", 200, 12000, true, 40, 0}, {2, "GET", "/explore/repos", 200, 26000, true, 80, 0},
		{8, "GET", "/assets/css/index.css?v=1.25.2", 304, 0, false, 4, 0}, {6, "GET", "/assets/js/index.js?v=1.25.2", 304, 0, false, 4, 0},
		{3, "GET", "/api/v1/repos/muster/website/issues?state=open", 200, 9400, false, 35, 0}, {2, "POST", "/muster/infrastruktur/issues/14/comments", 303, 0, false, 140, 1600},
	},
	"git-client": {
		{8, "GET", "/muster/infrastruktur.git/info/refs?service=git-upload-pack", 200, 3800, false, 60, 0}, {5, "POST", "/muster/infrastruktur.git/git-upload-pack", 200, 184000, false, 240, 900},
		{3, "GET", "/muster/website.git/info/refs?service=git-upload-pack", 200, 2900, false, 55, 0}, {2, "POST", "/muster/website.git/git-receive-pack", 200, 1200, false, 420, 64000},
	},
	"wiki.muster.example": {
		{6, "GET", "/books/it-handbuch", 200, 24000, true, 90, 0}, {5, "GET", "/books/it-handbuch/page/vpn-einrichten", 200, 31000, true, 110, 0},
		{4, "GET", "/books/personal/page/urlaubsantrag", 200, 27000, true, 95, 0}, {3, "GET", "/books/vertrieb/page/preisliste-und-rabatte", 200, 29000, true, 100, 0},
		{3, "GET", "/search?term=drucker", 200, 22000, true, 180, 0}, {2, "GET", "/books/it-handbuch/page/drucker-einrichten", 200, 26000, true, 100, 0},
		{2, "GET", "/", 200, 21000, true, 85, 0}, {1, "GET", "/login", 200, 9000, true, 30, 0},
		{8, "GET", "/dist/app.js?version=v25.11", 304, 0, false, 3, 0}, {6, "GET", "/dist/styles.css?version=v25.11", 304, 0, false, 3, 0},
		{3, "GET", "/uploads/images/gallery/2026-10/vpn-client.png", 200, 148000, false, 12, 0}, {2, "PUT", "/ajax/page/{n}/save-draft", 200, 240, false, 60, 9000},
	},
	"paperless.muster.example": {
		{5, "GET", "/dashboard", 200, 7400, true, 40, 0}, {4, "GET", "/documents?sort=created&reverse=1", 200, 7400, true, 40, 0},
		{3, "GET", "/documents/{n}/details", 200, 7400, true, 45, 0}, {10, "GET", "/api/documents/?page=1&page_size=50&ordering=-created&truncate_content=true", 200, 42000, false, 160, 0},
		{6, "GET", "/api/documents/{n}/thumb/", 200, 24000, false, 35, 0}, {4, "GET", "/api/ui_settings/", 200, 3100, false, 20, 0},
		{4, "GET", "/api/tasks/?acknowledged=false", 200, 140, false, 15, 0}, {3, "GET", "/api/statistics/", 200, 900, false, 90, 0},
		{2, "GET", "/api/documents/{n}/preview/", 200, 380000, false, 120, 0}, {1, "POST", "/api/documents/post_document/", 200, 40, false, 260, 1200000},
		{5, "GET", "/static/frontend/de-DE/main.js", 304, 0, false, 3, 0},
	},
	"status.muster.example": {
		{6, "GET", "/status/muster", 200, 9800, true, 20, 0}, {10, "GET", "/api/public/status/muster", 200, 4300, false, 15, 0},
		{3, "GET", "/assets/status-6d1f0a2c.js", 304, 0, false, 3, 0}, {1, "GET", "/", 302, 0, false, 3, 0},
	},
	"home.muster.example": {
		{6, "GET", "/lovelace/0", 200, 6100, true, 30, 0}, {3, "GET", "/energy", 200, 6100, true, 30, 0},
		{5, "GET", "/frontend_latest/app.{hash}.js", 304, 0, false, 4, 0}, {3, "GET", "/auth/providers", 200, 180, false, 12, 0},
		{4, "GET", "/api/camera_proxy/camera.eingang?token={hash}", 200, 54000, false, 260, 0},
	},
	"nas.muster.example": {
		{4, "GET", "/", 200, 5200, true, 25, 0}, {8, "POST", "/webapi/entry.cgi", 200, 2600, false, 45, 400},
		{3, "GET", "/webman/3rdparty/SynologyDrive/index.cgi", 200, 8800, true, 60, 0},
	},
	"cloud.muster.example": {
		{6, "GET", "/", 301, 0, false, 1, 0}, {4, "GET", "/index.php/s/{token}", 301, 0, false, 1, 0},
	},
	"bots": {
		{8, "GET", "/robots.txt", 200, 120, false, 3, 0}, {6, "GET", "/", 302, 0, false, 4, 0},
		{3, "GET", "/login", 200, 14000, true, 50, 0}, {2, "GET", "/sitemap.xml", 404, 1900, false, 3, 0},
		{2, "GET", "/favicon.ico", 200, 4300, false, 3, 0},
	},
	"scan": {
		{8, "GET", "/.env", 404, 1900, false, 4, 0}, {6, "GET", "/wp-login.php", 404, 1900, false, 5, 0},
		{4, "GET", "/.git/config", 404, 1900, false, 4, 0}, {3, "GET", "/phpmyadmin/index.php", 404, 1900, false, 5, 0},
		{3, "POST", "/xmlrpc.php", 404, 1900, false, 5, 260}, {3, "GET", "/vendor/phpunit/phpunit/src/Util/PHP/eval-stdin.php", 404, 1900, false, 4, 0},
		{2, "GET", "/actuator/health", 404, 1900, false, 4, 0}, {2, "GET", "/cgi-bin/luci/;stok=/locale", 404, 1900, false, 4, 0},
		{2, "GET", "/owa/auth/logon.aspx", 404, 1900, false, 5, 0}, {2, "GET", "/autodiscover/autodiscover.json?@zdi/Powershell", 404, 1900, false, 4, 0},
		{6, "GET", "/", 404, 1900, false, 3, 0}, {3, "GET", "/robots.txt", 404, 1900, false, 3, 0},
		{2, "GET", "/server-status", 404, 1900, false, 3, 0}, {2, "GET", "/.aws/credentials", 404, 1900, false, 3, 0},
		{1, "GET", "/?x=${jndi:ldap://203.0.113.66:1389/a}", 403, 1900, false, 6, 0},
	},
}

// proxyUptime is what PK95 Uptime asks for.
var proxyUptime = []struct {
	host, path string
	bytes      int
}{
	{"nextcloud.muster.example", "/status.php", 180},
	{"vault.muster.example", "/alive", 32},
	{"git.muster.example", "/api/healthz", 120},
	{"wiki.muster.example", "/status", 90},
	{"paperless.muster.example", "/favicon.ico", 15000},
	{"status.muster.example", "/api/public/status/muster", 4300},
	{"home.muster.example", "/manifest.json", 1400},
}

// proxyWeight is a choice with its weight.
type proxyWeight struct {
	key    string
	weight int
}

var (
	proxyProfiles = []proxyWeight{{"lan", 30}, {"sync", 14}, {"remote", 13}, {"apps", 5}, {"uptime", 16}, {"bots", 4}, {"scan", 9}, {"redirect", 3}, {"external", 6}}
	proxyLANHosts = []proxyWeight{{"nextcloud.muster.example", 42}, {"wiki.muster.example", 18}, {"paperless.muster.example", 14}, {"git.muster.example", 10},
		{"vault.muster.example", 8}, {"home.muster.example", 3}, {"nas.muster.example", 3}, {"status.muster.example", 2}}
	proxyRemoteHosts = []proxyWeight{{"nextcloud.muster.example", 38}, {"vault.muster.example", 18}, {"git.muster.example", 12},
		{"wiki.muster.example", 14}, {"paperless.muster.example", 8}, {"home.muster.example", 10}}
	proxyBotHosts = []proxyWeight{{"status.muster.example", 40}, {"nextcloud.muster.example", 22}, {"vault.muster.example", 10},
		{"git.muster.example", 14}, {"wiki.muster.example", 8}, {"shop.muster.example", 6}}
	proxyScanHosts = []proxyWeight{{"nextcloud.muster.example", 12}, {"vault.muster.example", 8}, {"git.muster.example", 6}, {"wiki.muster.example", 6},
		{"status.muster.example", 6}, {"home.muster.example", 5}, {proxyPublicIP, 22}, {"", 14}, {"shop.muster.example", 8},
		{"autodiscover.muster.example", 6}, {"mail.muster.example", 7}}
)

// proxyPick draws one of a list by weight.
func proxyPick[T any](r *random, list []T, weight func(T) int) T {
	sum := 0
	for _, v := range list {
		sum += weight(v)
	}
	x := r.Float(0, float64(sum))
	for _, v := range list {
		x -= float64(weight(v))
		if x <= 0 {
			return v
		}
	}
	return list[len(list)-1]
}

func proxyKey(r *random, list []proxyWeight) string {
	return proxyPick(r, list, func(w proxyWeight) int { return w.weight }).key
}

func proxyRoutePick(r *random, list []proxyRoute) proxyRoute {
	return proxyPick(r, list, func(x proxyRoute) int { return x.weight })
}

func proxyOne[T any](r *random, list []T) T { return list[r.Int(0, len(list)-1)] }

// proxyHash01 is a number from 0 to 1 that stays the same for a key.
func proxyHash01(key string) float64 { return float64(crc32.ChecksumIEEE([]byte(key))) / 4294967295 }

// proxyRound1 rounds to one decimal, half away from zero.
func proxyRound1(x float64) float64 { return math.Round(x*10) / 10 }

// proxyRow is one request of the access log, without its id and time.
type proxyRow struct {
	host, method, path, proto, ip, country, client, ua, referer string
	status, bytes, bytesIn                                      int
	ms                                                          float64
	bot, page                                                   bool
}

func (x proxyRow) log(id, ts int64) M {
	return M{"id": id, "ts": ts, "host": x.host, "method": x.method, "path": x.path, "proto": x.proto, "status": x.status, "bytes": x.bytes,
		"bytes_in": x.bytesIn, "duration_ms": x.ms, "ip": x.ip, "country": x.country, "client": x.client, "is_bot": x.bot, "ua": x.ua, "referer": x.referer}
}

// proxyRequest draws one request. A request at ts (ms) during the outage of Paperless fails with 502; ts 0
// places it nowhere.
func proxyRequest(r *random, now, ts int64) proxyRow {
	var (
		p               proxyPeer
		domain, referer string
		route           proxyRoute
		proto           = "HTTP/2.0"
	)
	switch proxyKey(r, proxyProfiles) {
	case "lan":
		p = proxyOne(r, proxyLAN)
		domain = proxyKey(r, proxyLANHosts)
		route = proxyRoutePick(r, proxyRoutes[domain])
	case "sync":
		if r.Int(0, 1) == 0 {
			p = proxyOne(r, proxyLAN[:10])
		} else {
			p = proxyOne(r, proxyRemote)
		}
		p.ua = proxyOne(r, proxySyncUA)
		domain = "nextcloud.muster.example"
		route = proxyRoutePick(r, proxyRoutes["nextcloud-sync"])
		if r.Int(0, 2) == 0 {
			proto = "HTTP/1.1"
		}
	case "remote":
		p = proxyOne(r, proxyRemote)
		domain = proxyKey(r, proxyRemoteHosts)
		route = proxyRoutePick(r, proxyRoutes[domain])
		if r.Int(0, 3) == 0 {
			proto = "HTTP/3.0"
		}
	case "apps":
		if r.Int(0, 2) == 0 {
			p = proxyOne(r, proxyLAN)
		} else {
			p = proxyOne(r, proxyRemote)
		}
		p.user = ""
		if r.Int(0, 2) == 0 {
			p.ua, domain, proto = "git/2.52.0", "git.muster.example", "HTTP/1.1"
			route = proxyRoutePick(r, proxyRoutes["git-client"])
		} else {
			p.ua, domain = "Bitwarden_Mobile/2026.11.0 (iOS 26.1; Model iPhone)", "vault.muster.example"
			route = proxyRoutePick(r, proxyRoutes["vault-app"])
		}
	case "uptime":
		p = proxyPeer{"192.168.10.5", "LAN", "", "Uptime-Monitor/1.0"}
		u := proxyOne(r, proxyUptime)
		domain, route, proto = u.host, proxyRoute{1, "GET", u.path, 200, u.bytes, false, 4, 0}, "HTTP/1.1"
	case "bots":
		p = proxyOne(r, proxyBots)
		domain = proxyKey(r, proxyBotHosts)
		route = proxyRoutePick(r, proxyRoutes["bots"])
		if domain == "shop.muster.example" {
			route.status, route.page = 404, false
		}
		proto = "HTTP/1.1"
	case "scan":
		p = proxyOne(r, proxyScanners)
		domain = proxyKey(r, proxyScanHosts)
		if p.ip == "203.0.113.77" {
			domain, route = "vault.muster.example", proxyRoute{1, "POST", "/identity/connect/token", 400, 180, false, 290, 700}
		} else {
			route = proxyRoutePick(r, proxyRoutes["scan"])
			// a reverse proxy in block mode refuses the obvious attacks itself
			if slices.Contains([]string{"nextcloud.muster.example", "vault.muster.example", "wiki.muster.example"}, domain) && r.Int(0, 3) == 0 {
				route.status = 403
			}
		}
		proto = "HTTP/1.1"
		if r.Int(0, 3) == 0 {
			proto = "HTTP/2.0"
		}
	case "redirect":
		if r.Int(0, 1) == 0 {
			p = proxyOne(r, proxyRemote)
		} else {
			k := r.Int(0, 24)
			p = proxyPeer{ip: "192.0.2." + strconv.Itoa(20+k), country: proxyCountries[k]}
		}
		p.ua = proxyOne(r, []string{proxyChrome, proxySafari, proxyIPhone, proxyFirefox})
		if r.Int(0, 2) == 0 {
			// http:// typed or linked: Caddy sends it to https
			domain, route, proto = proxyOne(r, proxyRedirected), proxyRoute{1, "GET", "/", 308, 0, false, 0, 0}, "HTTP/1.1"
		} else {
			domain = "cloud.muster.example"
			route = proxyRoutePick(r, proxyRoutes[domain])
		}
	default: // customers and partners: share links and the status page
		k := r.Int(0, 24)
		p = proxyPeer{ip: "192.0.2." + strconv.Itoa(20+k), country: proxyCountries[k]}
		p.ua = proxyOne(r, proxyVisitorUA)
		if r.Int(0, 2) == 0 {
			domain = "status.muster.example"
			route = proxyRoutePick(r, proxyRoutes[domain])
		} else {
			domain = "nextcloud.muster.example"
			route = proxyRoutePick(r, proxyRoutes["nextcloud-share"])
			if r.Int(0, 3) == 0 {
				referer = "https://outlook.office.com/"
			}
		}
	}

	user := p.user
	if user == "" {
		user = "a.schmidt"
	}
	n, token, icon := r.Int(120, 4890), proxyOne(r, proxyTokens), proxyOne(r, proxyIcons)
	hash := md5.Sum([]byte(strconv.Itoa(r.Int(1, 6))))
	path := strings.NewReplacer("{user}", user, "{n}", strconv.Itoa(n), "{token}", token, "{icon}", icon, "{hash}", hex.EncodeToString(hash[:])[:10]).Replace(route.path)
	status, bytes, page := route.status, route.bytes, route.page
	if status == 304 && r.Int(0, 3) == 0 {
		status, bytes = 200, r.Int(80_000, 640_000)
	}
	if bytes > 0 {
		bytes = int(math.Round(float64(bytes) * r.Float(0.6, 1.4)))
	}
	faster, slower := r.Float(0.5, 1.8), r.Float(0.2, 2.0)
	ms := proxyRound1(float64(float64(route.ms)*faster) + slower)
	if domain == "paperless.muster.example" && ts > 0 && ts >= now-proxyOutageStart*1000 && ts < now-proxyOutageEnd*1000 {
		status, bytes, ms, page = 502, 2140, proxyRound1(r.Float(0.4, 2.5)), false
	}
	if page && referer == "" && r.Int(0, 2) == 0 {
		referer = "https://" + domain + "/"
	}
	client, bot := proxyClassify(p.ua)
	bytesIn := 0
	if route.in > 0 {
		bytesIn = int(math.Round(float64(route.in) * r.Float(0.5, 1.6)))
	} else {
		bytesIn = r.Int(180, 900)
	}
	return proxyRow{host: domain, method: route.method, path: path, proto: proto, status: status, bytes: bytes, bytesIn: bytesIn, ms: ms,
		ip: p.ip, country: p.country, client: client, bot: bot, ua: p.ua, referer: referer,
		page: page && route.method == "GET" && status >= 200 && status < 300}
}

var proxyBotUA = regexp.MustCompile(`bot\b|bot/|crawl|spider|slurp|scan|probe|headless|fetch`)

// proxyClients are the names PK95 Proxy knows from the user agent, the first match counts.
var proxyClients = []struct {
	needle, name string
	bot          bool
}{
	{"googlebot", "Googlebot", true}, {"bingbot", "Bingbot", true}, {"applebot", "Applebot", true}, {"gptbot", "GPTBot", true},
	{"ahrefsbot", "AhrefsBot", true}, {"censys", "Censys", true}, {"zgrab", "zgrab", true}, {"masscan", "masscan", true}, {"nuclei", "Nuclei", true},
	{"curl/", "curl", false}, {"python", "Python", true}, {"go-http-client", "Go-HTTP-Client", true}, {"edg/", "Edge", false},
	{"firefox/", "Firefox", false}, {"crios/", "Chrome", false}, {"chrome/", "Chrome", false}, {"safari/", "Safari", false},
}

// proxyClassify gives the client name and bot flag PK95 Proxy derives from a user agent.
func proxyClassify(ua string) (string, bool) {
	lower := strings.ToLower(ua)
	bot := proxyBotUA.MatchString(lower)
	for _, c := range proxyClients {
		if strings.Contains(lower, c.needle) {
			return c.name, c.bot || bot
		}
	}
	if cut := strings.IndexAny(ua, "/ ("); cut > 0 {
		return ua[:cut], bot
	}
	return ua, bot
}

// proxyHit is a request with its place in the access log.
type proxyHit struct {
	id, ts int64
	proxyRow
}

// minute is the requests of one minute (minutes since 1970), oldest first. They stay the same on every load.
func (t proxyTraffic) minute(m int64) []proxyHit {
	count := proxyCount(m)
	if count == 0 {
		return nil
	}
	r := newRandom("proxy-minute-" + strconv.FormatInt(m, 10))
	offsets := make([]int, count)
	for i := range offsets {
		offsets[i] = r.Int(0, 59_999)
	}
	slices.Sort(offsets)
	hits := make([]proxyHit, count)
	for i, offset := range offsets {
		ts := m*60_000 + int64(offset)
		hits[i] = proxyHit{(m-proxyIDBase)*256 + int64(i), ts, proxyRequest(r, t.now, ts)}
	}
	return hits
}

// proxyCount is the number of requests in a minute: busy in working hours, quiet at night and on weekends.
func proxyCount(minute int64) int {
	ts := minute*60 + 30
	_, offset := time.Unix(ts/3600*3600, 0).In(format.Zone).Zone()
	local := ts + int64(offset)
	day := local / 86400
	rate := proxyRate[local%86400/3600]
	if weekday := (day + 4) % 7; weekday == 0 || weekday == 6 { // 0 = Sunday
		rate = 0.12 + float64(0.4*rate)
	}
	d, m := proxyHash01("d"+strconv.FormatInt(day, 10)), proxyHash01("m"+strconv.FormatInt(minute, 10))
	return int(math.Round(rate * 60 * (0.9 + float64(0.2*d)) * (0.85 + float64(0.3*m))))
}

// between counts the requests between two moments (ms), the current minute pro rata.
func (t proxyTraffic) between(from, to int64) float64 {
	to = min(to, t.now)
	sum := 0.0
	for m := from / 60_000; m*60_000 < to; m++ {
		start, end := max(from, m*60_000), min(to, (m+1)*60_000)
		if end > start {
			sum += float64(int64(proxyCount(m))*(end-start)) / 60_000
		}
	}
	return sum
}

// proxySample is a fixed sample of requests that the statistics take their shares from.
var proxySample = sync.OnceValue(func() []proxyRow {
	r := newRandom("proxy-sample")
	rows := make([]proxyRow, 8000)
	for i := range rows {
		rows[i] = proxyRequest(r, 0, 0)
	}
	return rows
})

// proxyFiltered is the sample with the filters of the statistics.
func proxyFiltered(host string, hideBots bool, exclude []string, client string) []proxyRow {
	var rows []proxyRow
	for _, x := range proxySample() {
		if (host == "" || x.host == host) && (!hideBots || !x.bot) && !slices.Contains(exclude, x.client) && (client == "" || x.client == client) {
			rows = append(rows, x)
		}
	}
	return rows
}
