<?php

namespace App\Modules\Dyndns\Concerns;

use App\Http\Support\Format;
use App\Models\InstalledApp;
use App\Modules\Concerns\TalksToApp;
use Illuminate\Support\Facades\Cache;

/**
 * Shared by the PK95 DynDNS pages: the provider catalog (GET /api/providers, static per app
 * version, cached), the German labels of states and codes, the conversion of the dynamic
 * provider fields and the write-only secrets, and formatting.
 *
 * Secrets: the app returns secret fields as {"set": bool}, never the value. A typed value never
 * lives in a public property (it would go back to the browser in the snapshot): the form sends
 * it as an argument of the save call (x-input.secret, x-modal :secrets), it is used for that one
 * request only. On PUT a missing secret stays, a string replaces it, null clears it.
 */
trait DyndnsPage
{
    use TalksToApp;

    public InstalledApp $installedApp;

    /** entry state → label, tone */
    public const ENTRY_STATES = [
        'ok' => ['Aktuell', 'green'],
        'pending' => ['Ausstehend', 'blue'],
        'retrying' => ['Neuer Versuch', 'amber'],
        'blocked' => ['Angehalten', 'rose'],
        'disabled' => ['Ausgeschaltet', 'gray'],
    ];

    /** block_reason → why the entry stopped */
    public const BLOCK_REASONS = [
        'badauth' => 'Der Anbieter hat die Zugangsdaten abgelehnt.',
        'nohost' => 'Der Anbieter kennt den Namen nicht.',
        'notfqdn' => 'Der Name ist kein vollständiger Hostname.',
        'numhost' => 'Zu viele Namen in einer Anfrage.',
        'notyours' => 'Der Name gehört nicht zu diesem Konto.',
        'abuse' => 'Der Anbieter hat das Konto wegen zu vieler Anfragen gesperrt.',
        'badagent' => 'Der Anbieter lehnt das Programm ab.',
        'limit' => 'Zu viele Aktualisierungen in 24 Stunden.',
        'config' => 'Die Einstellungen passen nicht zum Eintrag.',
    ];

    /** account state → label, tone */
    public const ACCOUNT_STATES = [
        'ok' => ['In Ordnung', 'green'],
        'auth_failed' => ['Anmeldung abgelehnt', 'rose'],
    ];

    /** state of a detected address → label, tone */
    public const IP_STATES = [
        'ok' => ['Erkannt', 'green'],
        'unconfirmed' => ['Wird bestätigt', 'blue'],
        'failed' => ['Nicht ermittelt', 'rose'],
        'cgnat' => ['CGNAT', 'amber'],
        'off' => ['Nicht benutzt', 'gray'],
    ];

    public const IP_VERSIONS = ['ipv4' => 'Nur IPv4', 'ipv6' => 'Nur IPv6', 'both' => 'IPv4 und IPv6'];

    public const FAMILIES = ['ipv4' => 'IPv4', 'ipv6' => 'IPv6', 'ipv6_prefix' => 'IPv6-Präfix', 'both' => 'IPv4 und IPv6'];

    public const KINDS = ['update' => 'Aktualisierung', 'ip_change' => 'IP-Wechsel', 'detect_failed' => 'Erkennung fehlgeschlagen'];

    /** history result → label, tone */
    public const RESULTS = [
        'ok' => ['Erfolgreich', 'green'],
        'error' => ['Fehler', 'amber'],
        'blocked' => ['Angehalten', 'rose'],
    ];

    public const TRIGGERS = ['change' => 'IP geändert', 'forced' => 'Regelmäßig', 'manual' => 'Von Hand', 'retry' => 'Neuer Versuch'];

    public const TONES = [
        'green' => 'bg-green-100 text-green-800 dark:bg-green-900/60 dark:text-green-100',
        'blue' => 'bg-cerulean-100 text-cerulean-800 dark:bg-cerulean-900/60 dark:text-cerulean-100',
        'amber' => 'bg-amber-100 text-amber-900 dark:bg-amber-900/60 dark:text-amber-100',
        'rose' => 'bg-rose-100 text-rose-800 dark:bg-rose-900/60 dark:text-rose-100',
        'gray' => 'bg-gray-100 text-gray-700 dark:bg-gray-700 dark:text-gray-200',
    ];

    /** the provider catalog is static per app version */
    public const PROVIDERS_TTL = 3600;

    /**
     * The providers of GET /api/providers keyed by id, and the reason when they failed.
     *
     * @return array{0: array<string, array<string, mixed>>, 1: ?string}
     */
    protected function providers(): array
    {
        $key = 'dyndns.providers.'.$this->installedApp->id.'.'.($this->installedApp->version ?? '');
        if (is_array($cached = Cache::get($key))) {
            return [$cached, null];
        }
        [$list, $error] = $this->load('/api/providers');
        if (! is_array($list)) {
            return [[], $error];
        }
        $providers = [];
        foreach ($list as $p) {
            if (is_array($p) && ($p['id'] ?? '') !== '') {
                $providers[(string) $p['id']] = $p;
            }
        }
        Cache::put($key, $providers, self::PROVIDERS_TTL);

        return [$providers, null];
    }

    /** Toast after a successful write. */
    protected function done(string $text): void
    {
        $this->dispatch('notice', kind: 'success', text: $text);
    }

    // --- dynamic provider fields ---------------------------------------------------------

    /**
     * @param  list<array<string, mixed>>  $fields  account_fields or entry_fields of a provider
     * @return list<array<string, mixed>>
     */
    public static function plainFields(array $fields): array
    {
        return array_values(array_filter($fields, fn ($f) => is_array($f) && ! ($f['secret'] ?? false) && ($f['key'] ?? '') !== ''));
    }

    /**
     * @param  list<array<string, mixed>>  $fields
     * @return list<array<string, mixed>>
     */
    public static function secretFields(array $fields): array
    {
        return array_values(array_filter($fields, fn ($f) => is_array($f) && ($f['secret'] ?? false) && ($f['key'] ?? '') !== ''));
    }

    /**
     * Form values of the plain fields: the stored value, else the field's default (ints and
     * strings as text, bools as bool).
     *
     * @param  list<array<string, mixed>>  $fields
     * @param  array<string, mixed>  $values
     * @return array<string, mixed>
     */
    public static function fieldsToForm(array $fields, array $values): array
    {
        $form = [];
        foreach (self::plainFields($fields) as $f) {
            $key = (string) $f['key'];
            $value = array_key_exists($key, $values) ? $values[$key] : ($f['default'] ?? null);
            $form[$key] = ($f['type'] ?? 'string') === 'bool' ? (bool) $value : (is_scalar($value) ? (string) $value : '');
        }

        return $form;
    }

    /**
     * Plain fields for the API: ints as numbers (anything else as typed, the app answers 422),
     * bools as bools, strings trimmed (multi-line text kept).
     *
     * @param  list<array<string, mixed>>  $fields
     * @param  array<string, mixed>  $form
     * @return array<string, mixed>
     */
    public static function fieldsToApi(array $fields, array $form): array
    {
        $out = [];
        foreach (self::plainFields($fields) as $f) {
            $key = (string) $f['key'];
            $value = $form[$key] ?? null;
            $out[$key] = match ($f['type'] ?? 'string') {
                'bool' => (bool) $value,
                'int' => preg_match('/^-?\d+$/', trim((string) $value)) ? (int) trim((string) $value) : trim((string) $value),
                'text' => (string) $value,
                default => trim((string) $value),
            };
        }

        return $out;
    }

    /**
     * The secrets of a save: typed values of the provider's secret fields (only those, only
     * non-empty strings), null for the ones to clear. Fields neither typed nor cleared stay
     * missing = unchanged.
     *
     * @param  list<array<string, mixed>>  $fields
     * @param  array<mixed>  $typed  {key: value} from the browser (secrets() in app.js)
     * @param  array<string, bool>  $clear
     * @return array<string, ?string>
     */
    public static function secretsToApi(array $fields, array $typed, array $clear = []): array
    {
        $out = [];
        foreach (self::secretFields($fields) as $f) {
            $key = (string) $f['key'];
            if (($clear[$key] ?? false) && ! ($f['required'] ?? false)) {
                $out[$key] = null;
            } elseif (is_string($typed[$key] ?? null) && $typed[$key] !== '') {
                $out[$key] = $typed[$key];
            }
        }

        return $out;
    }

    // --- formatting ----------------------------------------------------------------------

    /** Unix milliseconds → "14.11.2026, 08:14", "–" for 0. */
    public static function when(int|float|null $ms): string
    {
        return $ms ? Format::fromMs((int) $ms)->format('d.m.Y, H:i') : '–';
    }

    /** Unix milliseconds → "vor 5 Minuten" / "in 3 Minuten", "–" for 0. */
    public static function ago(int|float|null $ms): string
    {
        return $ms ? Format::fromMs((int) $ms)->locale('de')->diffForHumans() : '–';
    }

    /**
     * @return array{0: string, 1: string} label, tone classes
     */
    public static function badge(array $map, string $state): array
    {
        [$label, $tone] = $map[$state] ?? [$state === '' ? '–' : $state, 'gray'];

        return [$label, self::TONES[$tone]];
    }

    /** the name of a provider id ("cloudflare" → "Cloudflare") */
    public static function providerName(array $providers, string $id): string
    {
        return (string) ($providers[$id]['name'] ?? $id);
    }
}
