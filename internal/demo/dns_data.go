package demo

// Data of the DNS sample.

// dnsDevice is a client of the network: its reverse-DNS name, its share of the queries, the share of
// them that is blocked, and its kind (c computer, m phone, s server, i IoT).
type dnsDevice struct {
	ip, host         string
	share, blockRate float64
	kind             byte
}

var dnsDevices = []dnsDevice{
	{"192.168.10.114", "mac-becker.fritz.box", 13, 0.11, 'c'},
	{"192.168.10.101", "nb-schmidt.fritz.box", 9, 0.16, 'c'},
	{"192.168.10.103", "nb-wagner.fritz.box", 8, 0.19, 'c'},
	{"192.168.10.102", "nb-weber.fritz.box", 7.5, 0.21, 'c'},
	{"192.168.10.104", "nb-hoffmann.fritz.box", 7, 0.13, 'c'},
	{"192.168.10.105", "nb-koch.fritz.box", 6.5, 0.14, 'c'},
	{"192.168.10.110", "pc-empfang.fritz.box", 5.5, 0.23, 'c'},
	{"192.168.10.113", "pc-technik1.fritz.box", 5.5, 0.12, 'c'},
	{"192.168.10.111", "pc-buchhaltung1.fritz.box", 5, 0.15, 'c'},
	{"192.168.10.112", "pc-buchhaltung2.fritz.box", 4.5, 0.16, 'c'},
	{"192.168.10.150", "iphone-schmidt.fritz.box", 4.5, 0.27, 'm'},
	{"192.168.10.151", "iphone-weber.fritz.box", 4, 0.31, 'm'},
	{"192.168.10.153", "iphone-wagner.fritz.box", 3.5, 0.26, 'm'},
	{"192.168.10.152", "pixel-becker.fritz.box", 3, 0.24, 'm'},
	{"192.168.10.60", "homeassistant.fritz.box", 4, 0.07, 'i'},
	{"192.168.10.10", "srv-dc01.fritz.box", 3.5, 0.02, 's'},
	{"192.168.10.51", "nextcloud.fritz.box", 2.5, 0.01, 's'},
	{"192.168.10.12", "srv-file01.fritz.box", 1.8, 0.01, 's'},
	{"192.168.10.20", "nas01.fritz.box", 1.6, 0.03, 's'},
	{"192.168.10.2", "pve1.fritz.box", 1.4, 0, 's'},
	{"192.168.10.3", "pve2.fritz.box", 1.2, 0, 's'},
	{"192.168.10.53", "gitea.fritz.box", 0.9, 0, 's'},
	{"192.168.10.55", "paperless.fritz.box", 0.8, 0.01, 's'},
	{"192.168.10.41", "drucker-og.fritz.box", 0.5, 0.04, 'i'},
	{"192.168.10.40", "drucker-eg.fritz.box", 0.2, 0.04, 'i'},
}

// dnsAnswered is a name that is answered. via: "" upstream, "record" and "zone" own entries, "ad" forwarded
// to the directory service, "allow" an allow list.
type dnsAnswered struct {
	name            string
	weight          int
	country, v4, v6 string
	kinds, via      string
}

var dnsAllowed = []dnsAnswered{
	{"outlook.office365.com", 62, "IE", "52.97.183.146, 52.97.201.226", "2603:1026:c0b::2", "cm", ""},
	{"login.microsoftonline.com", 48, "IE", "20.190.159.68, 40.126.31.69", "2603:1026:3000:c0::5", "cm", ""},
	{"teams.microsoft.com", 41, "NL", "52.113.194.132", "", "cm", ""},
	{"www.google.com", 36, "DE", "142.250.185.68", "2a00:1450:4001:829::2004", "cm", ""},
	{"nextcloud.muster.example", 33, "", dnsProxyIP, "", "cm", "record"},
	{"ad.muster.example", 28, "", "192.168.10.10", "", "cs", "ad"},
	{"graph.microsoft.com", 24, "IE", "20.190.160.20", "", "cm", ""},
	{"api.datev.de", 21, "DE", "193.27.50.164", "", "c", ""},
	{"clients4.google.com", 18, "DE", "142.250.186.142", "2a00:1450:4001:80b::200e", "cm", ""},
	{"portal.office.com", 16, "NL", "52.109.76.240", "", "c", ""},
	{"update.googleapis.com", 15, "DE", "172.217.16.195", "", "c", ""},
	{"ocsp.digicert.com", 14, "US", "192.229.211.108", "", "cs", ""},
	{"fonts.gstatic.com", 13, "DE", "142.250.185.99", "", "cm", ""},
	{"git.muster.example", 12, "", dnsProxyIP, "", "cs", "record"},
	{"web.whatsapp.com", 11, "DE", "157.240.0.53", "", "cm", ""},
	{"www.youtube.com", 11, "DE", "142.250.181.238", "2a00:1450:4001:81c::200e", "cm", ""},
	{"wiki.muster.example", 10, "", dnsProxyIP, "", "c", "record"},
	{"gateway.icloud.com", 10, "US", "17.248.211.67", "", "m", ""},
	{"de.wikipedia.org", 9, "NL", "185.15.59.224", "2a02:ec80:300:ed1a::1", "cm", ""},
	{"www.amazon.de", 9, "IE", "52.95.115.255", "", "cm", ""},
	{"deb.debian.org", 8, "US", "151.101.38.132", "", "s", ""},
	{"download.proxmox.com", 7, "AT", "212.224.123.70", "", "s", ""},
	{"vault.muster.example", 7, "", dnsProxyIP, "", "cm", "record"},
	{"_ldap._tcp.dc._msdcs.ad.muster.example", 6, "", "SRV 0 100 389 srv-dc01.ad.muster.example", "", "c", "ad"},
	{"api.github.com", 6, "DE", "140.82.121.6", "", "cs", ""},
	{"www.elster.de", 6, "DE", "193.109.238.75", "", "c", ""},
	{"paperless.muster.example", 6, "", dnsProxyIP, "", "c", "record"},
	{"connectivitycheck.gstatic.com", 6, "DE", "142.250.185.67", "", "m", ""},
	{"nas01.muster.internal", 5, "", "192.168.10.20", "", "cs", "zone"},
	{"www.tagesschau.de", 5, "DE", "23.62.226.181", "", "cm", ""},
	{"mtalk.google.com", 4, "DE", "142.250.102.188", "", "m", ""},
	{"services.home-assistant.io", 4, "US", "104.26.4.238", "", "i", ""},
	{"de.pool.ntp.org", 4, "DE", "178.63.9.212", "", "is", ""},
	{"api.spotify.com", 4, "US", "35.186.224.25", "", "m", ""},
	{"www.googleadservices.com", 3, "DE", "142.250.186.66", "", "cm", "allow"},
	{"drucker-og.muster.internal", 2, "", "192.168.10.41", "", "c", "zone"},
}

// dnsBlockedName is a name that is blocked by a list, a custom rule or a service (kind).
type dnsBlockedName struct {
	name    string
	weight  int
	kind    string
	list    int
	service string
	rule    string
	country string
	kinds   string
}

var dnsBlocked = []dnsBlockedName{
	{"self.events.data.microsoft.com", 40, "list", 2, "", "||data.microsoft.com^", "US", "c"},
	{"settings-win.data.microsoft.com", 26, "custom", 0, "", "||settings-win.data.microsoft.com^", "US", "c"},
	{"app-measurement.com", 24, "list", 1, "", "||app-measurement.com^", "US", "m"},
	{"www.googletagmanager.com", 22, "list", 1, "", "||googletagmanager.com^", "DE", "cm"},
	{"googleads.g.doubleclick.net", 19, "list", 1, "", "||doubleclick.net^", "DE", "cm"},
	{"mobile.events.data.microsoft.com", 17, "list", 2, "", "||data.microsoft.com^", "IE", "cm"},
	{"www.google-analytics.com", 15, "list", 1, "", "||google-analytics.com^", "DE", "cm"},
	{"incoming.telemetry.mozilla.org", 12, "list", 2, "", "||telemetry.mozilla.org^", "US", "c"},
	{"connect.facebook.net", 11, "list", 1, "", "||connect.facebook.net^", "DE", "cm"},
	{"metrics.icloud.com", 10, "list", 2, "", "||metrics.icloud.com^", "US", "m"},
	{"pagead2.googlesyndication.com", 9, "list", 1, "", "||googlesyndication.com^", "DE", "cm"},
	{"browser.events.data.msn.com", 8, "list", 2, "", "||events.data.msn.com^", "US", "c"},
	{"bat.bing.com", 7, "list", 1, "", "||bat.bing.com^", "US", "c"},
	{"px.ads.linkedin.com", 6, "list", 1, "", "||ads.linkedin.com^", "US", "cm"},
	{"c.amazon-adsystem.com", 6, "list", 1, "", "||amazon-adsystem.com^", "US", "cm"},
	{"www.tiktok.com", 5, "service", 0, "tiktok", "||tiktok.com^", "DE", "m"},
	{"sb.scorecardresearch.com", 5, "list", 1, "", "||scorecardresearch.com^", "US", "cm"},
	{"api.mixpanel.com", 4, "list", 2, "", "||mixpanel.com^", "US", "m"},
	{"www.temu.com", 4, "service", 0, "temu", "||temu.com^", "US", "cm"},
	{"api.segment.io", 3, "list", 2, "", "||segment.io^", "US", "ci"},
	{"analytics.tiktok.com", 3, "service", 0, "tiktok", "||tiktok.com^", "SG", "m"},
	{"vortex.data.microsoft.com", 3, "custom", 0, "", "||vortex.data.microsoft.com^", "US", "cs"},
	{"de.shein.com", 2, "service", 0, "shein", "||shein.com^", "US", "m"},
	{"cdn-telemetry.example-updater.top", 2, "list", 3, "", "||example-updater.top^", "RU", "c"},
	{"dhl-zustellung-paket.info", 1, "list", 4, "", "||dhl-zustellung-paket.info^", "NL", "cm"},
}

// dnsCountryBlocked are names that are answered, but every address is in a blocked country.
var dnsCountryBlocked = []struct{ name, country, kinds string }{
	{"www.aliyun.com", "CN", "c"},
	{"hm.baidu.com", "CN", "cm"},
	{"yandex.ru", "RU", "c"},
}

type dnsList struct {
	id         int
	name, url  string
	kind       string
	enabled    bool
	rules      int
	minutesAgo int // last update
}

var dnsLists = []dnsList{
	{1, "AdGuard DNS filter", "https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt", "block", true, 71482, 197},
	{2, "HaGeZi Multi Normal", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/multi.txt", "block", true, 248316, 197},
	{3, "HaGeZi Threat Intelligence Feeds", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/tif.txt", "block", true, 612047, 196},
	{4, "Phishing Army", "https://phishing.army/download/phishing_army_blocklist.txt", "block", true, 151302, 196},
	{5, "OISD Big", "https://big.oisd.nl/", "block", false, 0, 0},
	{6, "HaGeZi Allowlist Referral", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/whitelist-referral.txt", "allow", true, 2184, 197},
}

// dnsBlockedServices are the services blocked for everybody.
var dnsBlockedServices = []string{"tiktok", "temu", "shein", "aliexpress", "deepseek", "roblox", "9gag", "tinder"}

// dnsServices are the services PK95 DNS knows.
var dnsServices = []struct{ id, name, group string }{
	{"facebook", "Facebook", "social"},
	{"instagram", "Instagram", "social"},
	{"tiktok", "TikTok", "social"},
	{"twitter", "X (Twitter)", "social"},
	{"snapchat", "Snapchat", "social"},
	{"pinterest", "Pinterest", "social"},
	{"reddit", "Reddit", "social"},
	{"linkedin", "LinkedIn", "social"},
	{"tumblr", "Tumblr", "social"},
	{"threads", "Threads", "social"},
	{"bluesky", "Bluesky", "social"},
	{"vk", "VK", "social"},
	{"whatsapp", "WhatsApp", "messenger"},
	{"telegram", "Telegram", "messenger"},
	{"signal", "Signal", "messenger"},
	{"discord", "Discord", "messenger"},
	{"skype", "Skype", "messenger"},
	{"viber", "Viber", "messenger"},
	{"wechat", "WeChat", "messenger"},
	{"youtube", "YouTube", "video"},
	{"netflix", "Netflix", "video"},
	{"twitch", "Twitch", "video"},
	{"disneyplus", "Disney+", "video"},
	{"primevideo", "Prime Video", "video"},
	{"vimeo", "Vimeo", "video"},
	{"dailymotion", "Dailymotion", "video"},
	{"spotify", "Spotify", "music"},
	{"deezer", "Deezer", "music"},
	{"soundcloud", "SoundCloud", "music"},
	{"steam", "Steam", "gaming"},
	{"epicgames", "Epic Games", "gaming"},
	{"roblox", "Roblox", "gaming"},
	{"minecraft", "Minecraft", "gaming"},
	{"playstation", "PlayStation Network", "gaming"},
	{"xboxlive", "Xbox Live", "gaming"},
	{"battlenet", "Battle.net", "gaming"},
	{"riotgames", "Riot Games", "gaming"},
	{"ea", "EA", "gaming"},
	{"amazon", "Amazon", "shopping"},
	{"ebay", "eBay", "shopping"},
	{"temu", "Temu", "shopping"},
	{"aliexpress", "AliExpress", "shopping"},
	{"shein", "SHEIN", "shopping"},
	{"chatgpt", "ChatGPT", "ai"},
	{"claude", "Claude", "ai"},
	{"gemini", "Google Gemini", "ai"},
	{"copilot", "Microsoft Copilot", "ai"},
	{"perplexity", "Perplexity", "ai"},
	{"mistral", "Mistral AI", "ai"},
	{"deepseek", "DeepSeek", "ai"},
	{"tinder", "Tinder", "other"},
	{"9gag", "9GAG", "other"},
}

// dnsClient is a configured client. Without own it uses the global settings, without services the
// global blocked services.
type dnsClient struct {
	id       int
	name     string
	ids      []string
	own      bool
	filter   bool
	safe     bool
	services []string
	daysAgo  int
}

var dnsClients = []dnsClient{
	{1, "PC-EMPFANG", []string{"192.168.10.110"}, true, true, true, []string{"tiktok", "instagram", "facebook", "netflix", "twitch", "steam", "epicgames", "roblox", "temu", "shein"}, 41},
	{2, "Buchhaltung", []string{"192.168.10.111", "192.168.10.112"}, false, true, false, []string{"tiktok", "temu", "shein", "aliexpress", "deepseek", "roblox", "9gag", "tinder", "netflix", "twitch", "steam", "primevideo"}, 38},
	{3, "Proxmox-Hosts", []string{"192.168.10.2", "192.168.10.3"}, true, false, false, nil, 52},
}

// dnsCountry has the share of the answers and of the list-blocked queries in percent and the clients.
type dnsCountry struct {
	code                string
	share, blockedShare float64
	clients             int
}

var dnsCountries = []dnsCountry{
	{"DE", 38, 14, 31},
	{"US", 26.5, 49, 30},
	{"IE", 9.4, 7.5, 27},
	{"NL", 7.1, 6, 26},
	{"FR", 3.2, 3.1, 19},
	{"GB", 2.7, 2.4, 18},
	{"SE", 1.5, 0.6, 12},
	{"CH", 1.2, 0.3, 9},
	{"FI", 1, 0.2, 7},
	{"AT", 0.9, 0.2, 8},
	{"BE", 0.7, 0.3, 6},
	{"PL", 0.6, 0.4, 5},
	{"DK", 0.45, 0.2, 5},
	{"SG", 0.35, 2.1, 6},
	{"JP", 0.25, 0.9, 4},
	{"CA", 0.22, 0.8, 4},
	{"IT", 0.2, 0.3, 4},
	{"ES", 0.18, 0.2, 3},
	{"CN", 0.12, 3.6, 5},
	{"NO", 0.08, 0.05, 3},
	{"RU", 0.06, 1.8, 3},
	{"AU", 0.05, 0.1, 2},
	{"IN", 0.05, 0.9, 2},
	{"BR", 0.04, 0.5, 2},
}

// dnsGeoBlocked is the country filter.
var dnsGeoBlocked = []string{"CN", "IR", "KP", "RU"}

// Queries per hour of a local day: always (servers, phones, IoT) and office work (weekdays).
var (
	dnsNight = [24]int{410, 380, 360, 350, 360, 390, 520, 700, 760, 760, 750, 740, 760, 750, 740, 740, 720, 690, 620, 560, 520, 490, 460, 430}
	dnsWork  = [24]int{0, 0, 0, 0, 0, 0, 380, 1500, 4400, 5400, 5250, 5050, 3550, 4650, 5100, 4800, 3900, 2300, 900, 300, 150, 80, 40, 10}
)

// dnsWeekday is the share of the office work per weekday, Monday first.
var dnsWeekday = [7]float64{1, 1.04, 0.98, 1.02, 0.86, 0.18, 0.08}

// dnsRules are the custom rules.
const dnsRules = `! Eigene Regeln der Muster GmbH
! Gepflegt von der IT (Thomas Becker). Bitte jede Änderung kurz kommentieren.

! --- Telemetrie von Windows und Office ---
||settings-win.data.microsoft.com^
||vortex.data.microsoft.com^
||watson.telemetry.microsoft.com^

! --- Werbung und Tracking, die die Listen nicht erwischen ---
||adclick.g.doubleclick.net^
||tracking.newsletter-versand.example^
/^ads?[0-9]*\.muster-werbenetz\.example$/

! --- Freigaben: von Listen fälschlich blockiert ---
@@||login.datev.de^
@@||www.elster.de^
@@||click.linksynergy.com^
@@||t.co^

! --- Nur IPv4 für den alten Scanner im EG ---
||scan.muster.internal^$dnstype=AAAA

! --- Lokale Namen in Hosts-Schreibweise ---
192.168.10.20 backup.muster.internal`

// dnsRecordRow is a record; ttl 0 means 300.
type dnsRecordRow struct {
	id        int
	name, typ string
	value     string
	days      int // created, days ago
	ttl, port int
	ptr, off  bool
	core      bool
}

// dnsProxyIP is the address of the reverse proxy.
const dnsProxyIP = "192.168.10.5"

var dnsRecords = []dnsRecordRow{
	{id: 101, name: "nextcloud.muster.example", typ: "A", value: dnsProxyIP, days: 47, core: true},
	{id: 102, name: "vault.muster.example", typ: "A", value: dnsProxyIP, days: 47, core: true},
	{id: 103, name: "git.muster.example", typ: "A", value: dnsProxyIP, days: 39, core: true},
	{id: 104, name: "wiki.muster.example", typ: "A", value: dnsProxyIP, days: 39, core: true},
	{id: 105, name: "paperless.muster.example", typ: "A", value: dnsProxyIP, days: 26, core: true},
	{id: 106, name: "status.muster.example", typ: "A", value: dnsProxyIP, days: 44, core: true},
	{id: 107, name: "home.muster.example", typ: "A", value: dnsProxyIP, days: 52},
	{id: 10, name: "router.muster.internal", typ: "A", value: "192.168.10.1", days: 58, ptr: true},
	{id: 11, name: "pve1.muster.internal", typ: "A", value: "192.168.10.2", days: 58, ptr: true},
	{id: 12, name: "pve2.muster.internal", typ: "A", value: "192.168.10.3", days: 58, ptr: true},
	{id: 13, name: "pk95.muster.internal", typ: "A", value: dnsProxyIP, days: 58, ptr: true},
	{id: 14, name: "nas01.muster.internal", typ: "A", value: "192.168.10.20", days: 58, ptr: true},
	{id: 15, name: "ap-eg.muster.internal", typ: "A", value: "192.168.10.30", days: 57},
	{id: 16, name: "ap-og.muster.internal", typ: "A", value: "192.168.10.31", days: 57},
	{id: 17, name: "drucker-eg.muster.internal", typ: "A", value: "192.168.10.40", days: 57, ptr: true},
	{id: 18, name: "drucker-og.muster.internal", typ: "A", value: "192.168.10.41", days: 57, ptr: true},
	{id: 19, name: "drucker.muster.internal", typ: "CNAME", value: "drucker-og.muster.internal", days: 1, ttl: 60},
	{id: 20, name: "homeassistant.muster.internal", typ: "A", value: "192.168.10.60", days: 50, ptr: true},
	{id: 21, name: "_ipp._tcp.muster.internal", typ: "SRV", value: "drucker-og.muster.internal", days: 57, port: 631},
	{id: 22, name: "muster.internal", typ: "TXT", value: "Interne Zone der Muster GmbH, gepflegt in PK95 DNS", days: 58},
	{id: 23, name: "test-vm.muster.internal", typ: "A", value: "192.168.10.99", days: 12, off: true},
}

// dnsCatalogEntry is a list PK95 DNS offers to add.
type dnsCatalogEntry struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
}

var dnsCatalog = []dnsCatalogEntry{
	{"AdGuard DNS filter", "https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt", "block", "Standardliste von AdGuard: Werbung, Tracking und Analyse-Dienste. Gut gepflegt, kaum Fehlalarme."},
	{"OISD Small", "https://small.oisd.nl/", "block", "Kompakte Liste gegen Werbung, Tracking und Schadsoftware. Ziel: nichts kaputt machen."},
	{"OISD Big", "https://big.oisd.nl/", "block", "Große Fassung von OISD mit deutlich mehr Domains. Sehr wenige Fehlalarme trotz hoher Abdeckung."},
	{"StevenBlack Unified Hosts", "https://raw.githubusercontent.com/StevenBlack/hosts/master/hosts", "block", "Bekannte Hosts-Datei aus mehreren Quellen: Werbung und Schadsoftware."},
	{"HaGeZi Light", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/light.txt", "block", "Leichte HaGeZi-Liste: Werbung, Tracking, Schadsoftware. Für Geräte, auf denen nichts stören darf."},
	{"HaGeZi Multi Normal", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/multi.txt", "block", "Ausgewogene Allround-Liste von HaGeZi: Werbung, Tracking, Metriken, Phishing, Schadsoftware."},
	{"HaGeZi Pro", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/pro.txt", "block", "Strengere HaGeZi-Liste mit mehr Tracking-Domains. Gelegentlich muss etwas freigegeben werden."},
	{"HaGeZi Threat Intelligence Feeds", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/tif.txt", "block", "Bedrohungsdaten: Schadsoftware, Phishing, Betrug, Krypto-Mining und Command-and-Control-Server."},
	{"1Hosts Lite", "https://adguardteam.github.io/HostlistsRegistry/assets/filter_24.txt", "block", "Ausgewogene Liste gegen Werbung, Tracking und Schadsoftware, ohne den Alltag zu stören."},
	{"AdAway", "https://adaway.org/hosts.txt", "block", "Hosts-Datei von AdAway, ursprünglich für Werbung in mobilen Apps."},
	{"Phishing Army", "https://phishing.army/download/phishing_army_blocklist.txt", "block", "Bekannte Phishing-Seiten aus mehreren Quellen (PhishTank, OpenPhish u. a.)."},
	{"Dan Pollock (someonewhocares)", "https://someonewhocares.org/hosts/zero/hosts", "block", "Seit vielen Jahren gepflegte Hosts-Datei gegen Werbung, Tracking und Schadsoftware."},
	{"HaGeZi Allowlist Referral", "https://raw.githubusercontent.com/hagezi/dns-blocklists/main/adblock/whitelist-referral.txt", "allow", "Freigabeliste: lässt Affiliate- und Weiterleitungslinks aus Mails und Suchergebnissen zu, die strenge Listen sonst sperren."},
}
