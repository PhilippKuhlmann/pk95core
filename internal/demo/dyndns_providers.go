package demo

import "maps"

// dynProviders is GET /api/providers of PK95 DynDNS 1.0.0, in its order.
func dynProviders() L {
	both, all := L{"ipv4", "ipv6"}, L{"ipv4", "ipv6", "both"}
	// field makes the description of an input; the keys of extra are added
	field := func(key, label, typ string, extra M) M {
		f := M{"key": key, "label": label, "type": typ, "required": true}
		maps.Copy(f, extra)
		return f
	}
	optional := func(key, label, typ string, extra M) M {
		extra["required"] = false
		return field(key, label, typ, extra)
	}
	with := func(help string, extra M) M {
		if help != "" {
			extra["help"] = help
		}
		return extra
	}
	user := func(label, help string, required bool) M {
		return field("username", label, "string", with(help, M{"required": required}))
	}
	pass := func(label, help string) M {
		return field("password", label, "string", with(help, M{"secret": true}))
	}
	secret := func(key, label string, extra M) M {
		extra["secret"] = true
		return field(key, label, "string", extra)
	}
	// provider has the defaults of a provider; the keys of extra replace them
	provider := func(id, name string, extra M) M {
		p := M{"id": id, "name": name, "families": both, "ip_versions": all, "combined": true, "can_create": false, "can_test": false,
			"max_entries": 0, "hostname_suffix": "", "help": "", "docs_url": "", "account_fields": L{}, "entry_fields": L{}}
		maps.Copy(p, extra)
		return p
	}
	zone := optional("zone", "Zone", "string", M{"help": "Leer lassen, um die Zone aus dem Hostnamen zu ermitteln."})
	create := optional("create_missing", "Eintrag anlegen, falls er fehlt", "bool", M{"default": false})
	ttl := func(label, help string) M {
		return optional("ttl", label, "int", M{"default": 0, "min": 0, "max": 86400, "help": help})
	}

	return L{
		provider("spdyn", "spDYN / SPDNS (Securepoint)", M{
			"help":           "Mit Update-Token: Benutzername leer lassen (der Hostname wird verwendet) und den Token als Passwort eintragen.",
			"docs_url":       "https://wiki.securepoint.de/SPDyn",
			"account_fields": L{user("Benutzername", "Leer = Hostname (bei Anmeldung mit Update-Token).", false), pass("Passwort oder Update-Token", "")}}),
		provider("cloudflare", "Cloudflare", M{"combined": false, "can_create": true, "can_test": true,
			"help":           "API-Token mit der Berechtigung „Zone → DNS → Bearbeiten“ für die betroffene Zone.",
			"docs_url":       "https://developers.cloudflare.com/api/",
			"account_fields": L{secret("token", "API-Token", M{})},
			"entry_fields": L{zone,
				ttl("TTL", "0 = unverändert, 1 = automatisch, sonst 60 bis 86400 Sekunden."),
				optional("proxied", "Über Cloudflare leiten", "select", M{"default": "keep",
					"options": L{M{"value": "keep", "label": "Unverändert"}, M{"value": "on", "label": "Ja"}, M{"value": "off", "label": "Nein"}}}),
				create}}),
		provider("ipv64", "IPv64.net", M{
			"help":           "Den DynDNS-Update-Key findet man im IPv64-Konto unter „DynDNS Updater“.",
			"docs_url":       "https://ipv64.net/dyndns_updater_api",
			"account_fields": L{secret("key", "DynDNS-Update-Key", M{})}}),
		provider("duckdns", "DuckDNS", M{"ip_versions": L{"ipv4", "both"}, "hostname_suffix": ".duckdns.org",
			"help":           "Hostname vollständig angeben, z. B. beispiel.duckdns.org.",
			"docs_url":       "https://www.duckdns.org/spec.jsp",
			"account_fields": L{secret("token", "Token", M{})}}),
		provider("desec", "deSEC", M{
			"help":           "Token mit DynDNS-Berechtigung aus dem deSEC-Konto.",
			"docs_url":       "https://desec.readthedocs.io/en/latest/dyndns/update-api.html",
			"account_fields": L{user("Benutzername", "Leer = Hostname.", false), secret("token", "Token", M{})}}),
		provider("hetzner", "Hetzner DNS", M{"combined": false, "can_create": true, "can_test": true,
			"help":           "API-Token (Lesen & Schreiben) aus dem Projekt der Hetzner Console, in dem die Zone liegt.",
			"docs_url":       "https://docs.hetzner.cloud/reference/cloud#zones",
			"account_fields": L{secret("token", "API-Token", M{})},
			"entry_fields":   L{zone, ttl("TTL beim Anlegen", "0 = Standard der Zone. Gilt nur für neu angelegte Einträge."), create}}),
		provider("ionos", "IONOS", M{"can_test": true, "max_entries": 1,
			"help":           "API-Schlüssel im Format „Präfix.Geheimnis“ aus dem IONOS-Entwicklerportal. Pro Schlüssel ist eine DynDNS-Konfiguration möglich: für jeden Hostnamen ein eigenes Konto anlegen.",
			"docs_url":       "https://developer.hosting.ionos.de/docs/dns",
			"account_fields": L{secret("api_key", "API-Schlüssel", M{"placeholder": "präfix.geheimnis"})}}),
		provider("strato", "Strato", M{
			"help":           "DynDNS muss im Strato-Kundenlogin für die Domain aktiviert sein.",
			"docs_url":       "https://www.strato.de/faq/domains/so-einfach-richten-sie-dyndns-fuer-ihre-domains-ein/",
			"account_fields": L{user("Benutzername (Domain)", "Die Domain, z. B. example.com.", true), pass("DynDNS-Passwort", "")}}),
		provider("dynu", "Dynu", M{
			"docs_url":       "https://www.dynu.com/DynamicDNS/IP-Update-Protocol",
			"account_fields": L{user("Benutzername", "", true), pass("Passwort", "Kontopasswort oder das IP-Update-Passwort.")}}),
		provider("noip", "No-IP", M{
			"help":           "Kostenlose Hostnamen müssen bei No-IP alle 30 Tage bestätigt werden.",
			"docs_url":       "https://www.noip.com/integrate/request",
			"account_fields": L{user("Benutzername", "Benutzername oder DDNS-Key-Benutzer.", true), pass("Passwort", "Passwort oder DDNS-Key-Passwort.")}}),
		provider("allinkl", "all-inkl (KAS)", M{
			"help":           "Den DDNS-Benutzer legt man im KAS unter „Tools → DDNS-Einstellungen“ an.",
			"docs_url":       "https://all-inkl.com/wichtig/anleitungen/kas/tools/ddns-einstellungen/",
			"account_fields": L{user("DDNS-Benutzer", "", true), pass("Passwort", "")}}),
		provider("dyndns2", "Generisch (DynDNS2)", M{
			"help": "Für Anbieter mit dem verbreiteten DynDNS2-Protokoll (/nic/update).",
			"account_fields": L{
				field("server", "Update-Adresse", "url", M{"placeholder": "https://dyndns.example.com/nic/update", "help": "Vollständige Adresse inklusive /nic/update."}),
				user("Benutzername", "", true), pass("Passwort oder Token", ""),
				optional("ipv6_param", "IPv6-Übergabe", "select", M{"default": "combined", "options": L{
					M{"value": "combined", "label": "myip=IPv4,IPv6"}, M{"value": "myipv6", "label": "myip und myipv6"},
					M{"value": "myip6", "label": "myip und myip6"}, M{"value": "separate", "label": "Getrennte Anfragen"}}}),
			}}),
		provider("url", "Generisch (URL)", M{
			"help": "Ruft eine beliebige Adresse auf. Platzhalter: {hostname}, {ipv4}, {ipv6}, {username}, {password}.",
			"account_fields": L{
				field("url", "Adresse", "url", M{"secret": true, "placeholder": "https://dyndns.example.com/update?host={hostname}&ip={ipv4}&ip6={ipv6}"}),
				optional("method", "Methode", "select", M{"default": "GET", "options": L{M{"value": "GET", "label": "GET"}, M{"value": "POST", "label": "POST"}}}),
				optional("body", "Inhalt (POST)", "text", M{"secret": true}),
				optional("content_type", "Content-Type (POST)", "string", M{"placeholder": "application/json"}),
				optional("username", "Benutzername", "string", M{"help": "Für {username}; mit Passwort auch als Basic-Auth."}),
				optional("password", "Passwort", "string", M{"secret": true}),
				optional("success_pattern", "Erfolg, wenn die Antwort passt (regulärer Ausdruck)", "regex", M{"help": "Leer = jede Antwort mit Status 2xx gilt als Erfolg."}),
			}}),
	}
}
