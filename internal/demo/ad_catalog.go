package demo

// adCatalog is the list of the curated Group Policy settings the app offers.
func adCatalog() L {
	pro, enterprise := L{"pro", "enterprise", "education"}, L{"enterprise", "education"}
	setting := func(key, scope, group, label, kind, help string, more M) M {
		return adMerge(M{"key": key, "scope": scope, "group": group, "label": label, "type": kind, "help": help}, more)
	}
	toggle := func(key, scope, group, label, help string, editions L) M {
		s := setting(key, scope, group, label, "bool", help, nil)
		if editions != nil {
			s["editions"] = editions
		}
		return s
	}
	minutes := func(key, label, help string) M {
		return setting(key, "computer", "Energie", label, "int", help, M{"min": 0, "max": 600, "unit": "Minuten"})
	}
	scripts := func(key, scope, label, help string) M {
		return setting(key, scope, "Skripte", label, "scripts", help, M{"max": 20})
	}
	option := func(value any, label string) M { return M{"value": value, "label": label} }
	weekdays := L{}
	for i, day := range []string{"Täglich", "Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"} {
		weekdays = append(weekdays, option(i, day))
	}

	return L{
		setting("screen_lock_minutes", "user", "Desktop", "Bildschirmsperre nach Inaktivität", "int",
			"Startet nach dieser Zeit den Bildschirmschoner mit Kennwortschutz.", M{"min": 1, "max": 600, "unit": "Minuten"}),
		setting("wallpaper_path", "user", "Desktop", "Hintergrundbild", "string",
			`Pfad zum Bild, am besten eine Freigabe, z. B. \\ad.example.com\NETLOGON\hintergrund.jpg.`, M{"max": 260}),
		setting("wallpaper_style", "user", "Desktop", "Bildanpassung", "enum", "Nur zusammen mit einem Hintergrundbild.", M{"options": L{
			option("fill", "Füllen"), option("fit", "Anpassen"), option("stretch", "Strecken"),
			option("center", "Zentrieren"), option("tile", "Kacheln"), option("span", "Über alle Bildschirme")}}),
		toggle("deny_control_panel", "user", "Einschränkungen", "Systemsteuerung und Einstellungen sperren",
			"Aktiviert: Systemsteuerung und Einstellungen-App sind gesperrt. Deaktiviert: ausdrücklich erlaubt, auch wenn eine andere Richtlinie sie sperrt.", nil),
		toggle("deny_cmd", "user", "Einschränkungen", "Eingabeaufforderung sperren",
			"Aktiviert: cmd.exe ist gesperrt, Anmeldeskripte laufen weiter. Deaktiviert: ausdrücklich erlaubt, auch wenn eine andere Richtlinie sie sperrt.", nil),
		toggle("deny_registry_tools", "user", "Einschränkungen", "Registrierungs-Editor sperren",
			"Aktiviert: regedit ist gesperrt. Deaktiviert: ausdrücklich erlaubt, auch wenn eine andere Richtlinie ihn sperrt.", nil),
		scripts("logon_scripts", "user", "Anmeldeskripte", "Dateiname in NETLOGON (z. B. logon.bat) oder UNC-Pfad. .ps1 läuft als PowerShell-Skript."),
		scripts("logoff_scripts", "user", "Abmeldeskripte", ""),
		toggle("removable_storage_deny", "computer", "Geräte", "Wechseldatenträger sperren (USB-Speicher)",
			"Aktiviert: Lesen und Schreiben auf allen Wechselspeichern (USB-Sticks, externe Platten, SD-Karten) ist gesperrt. Deaktiviert: ausdrücklich erlaubt, auch wenn eine andere Richtlinie sie sperrt.", nil),
		setting("windows_update_mode", "computer", "Windows Update", "Automatische Updates", "enum", "", M{"options": L{
			option("off", "Aus"), option("notify", "Vor dem Herunterladen benachrichtigen"),
			option("download", "Herunterladen, vor der Installation benachrichtigen"), option("auto", "Automatisch installieren")}}),
		setting("windows_update_day", "computer", "Windows Update", "Installationstag", "enum", "Nur mit „Automatisch installieren“.", M{"options": weekdays}),
		setting("windows_update_hour", "computer", "Windows Update", "Installationszeit", "int", "Nur mit „Automatisch installieren“.",
			M{"min": 0, "max": 23, "unit": "Uhr"}),
		toggle("hide_last_username", "computer", "Anmeldung", "Letzten Benutzernamen nicht anzeigen",
			"Aktiviert: Der Anmeldebildschirm zeigt den zuletzt angemeldeten Benutzer nicht an. Deaktiviert: Er wird angezeigt.", nil),
		setting("logon_banner_title", "computer", "Anmeldung", "Hinweis vor der Anmeldung: Titel", "string", "", M{"max": 200}),
		setting("logon_banner_text", "computer", "Anmeldung", "Hinweis vor der Anmeldung: Text", "text", "", M{"max": 2000}),
		scripts("startup_scripts", "computer", "Startskripte", ""),
		toggle("firewall_enabled", "computer", "Sicherheit", "Windows-Firewall einschalten (alle Profile)",
			"Aktiviert: Die Firewall ist im Domänen-, privaten und öffentlichen Profil an und lässt sich lokal nicht abschalten. Deaktiviert: Die Firewall ist in allen Profilen aus (nicht empfohlen).", nil),
		toggle("defender_realtime", "computer", "Sicherheit", "Microsoft Defender: Echtzeitschutz erzwingen",
			"Aktiviert: Der Echtzeitschutz ist immer an. Deaktiviert: Der Echtzeitschutz wird abgeschaltet (nicht empfohlen). Wirkt nur, wenn Microsoft Defender der aktive Virenschutz ist; bei eingeschaltetem Manipulationsschutz ignoriert Windows das Abschalten.", nil),
		toggle("defender_pua", "computer", "Sicherheit", "Microsoft Defender: potenziell unerwünschte Apps blockieren",
			"Aktiviert: Adware, Bundler und ähnliche Programme werden blockiert. Deaktiviert: kein PUA-Schutz. Nur mit Microsoft Defender als Virenschutz.", nil),
		toggle("autorun_off", "computer", "Sicherheit", "AutoRun und automatische Wiedergabe abschalten",
			"Aktiviert: Kein AutoRun und keine automatische Wiedergabe für alle Laufwerke und Geräte (USB-Sticks, DVDs, Kameras). Deaktiviert: Windows-Standardverhalten.", nil),
		toggle("llmnr_off", "computer", "Sicherheit", "Multicast-Namensauflösung (LLMNR) abschalten",
			"Aktiviert: kein LLMNR, das schützt vor dem Abgreifen von Anmeldedaten per Namens-Spoofing. Deaktiviert: LLMNR bleibt an. Namen löst dann nur noch DNS auf.", nil),
		toggle("netbios_off", "computer", "Sicherheit", "NetBIOS-Namensauflösung abschalten",
			"Aktiviert: keine NetBIOS-Namensauflösung. Deaktiviert: erlaubt. Wirkt erst ab Windows 11 22H2; ältere Windows-Versionen ignorieren die Einstellung.", nil),
		toggle("rdp_allow", "computer", "Remotedesktop", "Remotedesktop-Verbindungen erlauben",
			"Aktiviert: Remotedesktop ist an, und die Windows-Firewall lässt TCP/UDP 3389 eingehend zu. Wer sich anmelden darf, regelt die lokale Gruppe Remotedesktopbenutzer. Deaktiviert: Remotedesktop ist gesperrt. Nur Windows Pro, Enterprise und Education; Home kann keine Verbindungen annehmen.", pro),
		toggle("rdp_require_nla", "computer", "Remotedesktop", "Authentifizierung auf Netzwerkebene (NLA) verlangen",
			"Aktiviert: Die Anmeldung wird geprüft, bevor eine Sitzung startet (empfohlen). Deaktiviert: Verbindungen ohne NLA sind erlaubt.", pro),
		toggle("consumer_features_off", "computer", "Datenschutz", "Microsoft-Verbraucherfeatures abschalten",
			"Aktiviert: keine automatisch installierten Vorschlags-Apps und Werbung im Startmenü. Deaktiviert: erlaubt. Wirkt nur unter Windows Enterprise und Education; Pro ignoriert die Einstellung.", enterprise),
		setting("telemetry_level", "computer", "Datenschutz", "Diagnosedaten (Telemetrie)", "enum",
			"Höchste Stufe, die Windows senden darf. Unter Pro und Home wirkt „Sicherheit“ wie „Erforderlich“.", M{"options": L{
				adMerge(option(0, "Sicherheit (nur Enterprise/Education)"), M{"editions": enterprise}),
				option(1, "Erforderliche Diagnosedaten"), option(3, "Optionale Diagnosedaten")}}),
		toggle("store_off", "computer", "Datenschutz", "Microsoft Store sperren",
			"Aktiviert: Die Store-App ist gesperrt; installierte Apps bekommen weiter Updates. Deaktiviert: erlaubt. Wirkt nur unter Windows Enterprise und Education; Pro ignoriert die Einstellung.", enterprise),
		minutes("display_off_ac_minutes", "Bildschirm aus nach (Netzbetrieb)", "0 = nie."),
		minutes("display_off_dc_minutes", "Bildschirm aus nach (Akku)", "0 = nie. Nur bei Geräten mit Akku."),
		minutes("sleep_ac_minutes", "Energiesparmodus nach (Netzbetrieb)", "0 = nie."),
		minutes("sleep_dc_minutes", "Energiesparmodus nach (Akku)", "0 = nie. Nur bei Geräten mit Akku."),
		setting("edge_startup_urls", "computer", "Microsoft Edge", "Beim Start öffnen", "text",
			"Eine Adresse pro Zeile (https://…), höchstens 20. Edge öffnet beim Start genau diese Seiten.", M{"max": 4000}),
		setting("edge_homepage", "computer", "Microsoft Edge", "Startseite (Home-Schaltfläche)", "string",
			"Adresse, z. B. https://intranet.example.com.", M{"max": 2000}),
		toggle("edge_password_manager_off", "computer", "Microsoft Edge", "Passwort-Manager von Edge abschalten",
			"Aktiviert: Edge bietet nicht an, Kennwörter zu speichern. Deaktiviert: erlaubt.", nil),
		toggle("onedrive_off", "computer", "OneDrive", "OneDrive abschalten",
			"Aktiviert: OneDrive kann nicht für die Dateisynchronisierung genutzt werden. Deaktiviert: erlaubt.", nil),
	}
}
