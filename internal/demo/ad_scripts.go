package demo

import "strings"

// adScript is a file in NETLOGON; age is the seconds since it changed.
type adScript struct {
	name, content string
	age           int
}

// adScripts are the scripts in NETLOGON.
func adScripts() []adScript {
	crlf := func(text string) string { return strings.ReplaceAll(text, "\n", "\r\n") }
	return []adScript{
		{"inventar.ps1", crlf(`# Startskript (GPO "Basisschutz Clients"): schreibt die Eckdaten des Rechners
# in die Inventarliste der IT. Läuft als SYSTEM beim Start.
param([string]$Ziel = '\\srv-file01\Allgemein\IT\Inventar')

$os  = Get-CimInstance Win32_OperatingSystem
$cs  = Get-CimInstance Win32_ComputerSystem
$bios = Get-CimInstance Win32_BIOS

[pscustomobject]@{
    Rechner    = $env:COMPUTERNAME
    Hersteller = $cs.Manufacturer
    Modell     = $cs.Model
    Seriennr   = $bios.SerialNumber
    Windows    = "$($os.Caption) $($os.Version)"
    RAM_GB     = [math]::Round($cs.TotalPhysicalMemory / 1GB)
    Stand      = Get-Date -Format 'yyyy-MM-dd HH:mm'
} | Export-Csv -Path (Join-Path $Ziel "$env:COMPUTERNAME.csv") -NoTypeInformation -Encoding UTF8`), 9*adDay + 4000},
		{"logon.bat", crlf(`@echo off
rem Anmeldeskript der Muster GmbH
rem Netzlaufwerke und Drucker kommen per Gruppenrichtlinie, hier nur der Rest.

rem Persönliches Laufwerk H: (falls die Richtlinie noch nicht gegriffen hat)
if not exist H:\ net use H: \\srv-file01\home\%USERNAME% /persistent:yes >nul 2>&1

rem Uhrzeit vom Domänencontroller holen
net time \\srv-dc01 /set /yes >nul 2>&1

rem Anmeldung protokollieren
echo %DATE% %TIME% %USERNAME% an %COMPUTERNAME% >> \\srv-file01\Allgemein\IT\Anmeldungen\%USERNAME%.log`), 34*adDay + 7200},
		{"signatur.ps1", crlf(`# Anmeldeskript: E-Mail-Signatur aus den AD-Daten des Benutzers erzeugen
$sys  = New-Object -ComObject 'ADSystemInfo'
$user = [adsi]"LDAP://$($sys.GetType().InvokeMember('UserName', 'GetProperty', $null, $sys, $null))"

$name    = $user.displayName
$titel   = $user.description
$mail    = $user.mail
$ordner  = Join-Path $env:APPDATA 'Microsoft\Signatures'
New-Item -ItemType Directory -Force -Path $ordner | Out-Null

@"
Mit freundlichen Grüßen
$name
$titel

Muster GmbH · Musterstraße 1 · 12345 Musterstadt
$mail · www.muster.example
"@ | Set-Content -Path (Join-Path $ordner 'Muster GmbH.txt') -Encoding UTF8`), 21*adDay + 3000},
		{"vertrieb.cmd", crlf(`@echo off
rem Zusatz für den Vertrieb: aktuelle Preislisten lokal spiegeln (für unterwegs)
robocopy \\srv-file01\Vertrieb\Preislisten "%USERPROFILE%\Preislisten" /MIR /R:1 /W:1 /NP /NFL /NDL >nul`), 63 * adDay},
	}
}
