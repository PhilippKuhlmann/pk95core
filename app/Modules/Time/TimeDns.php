<?php

namespace App\Modules\Time;

use App\Models\AppEvent;
use App\Models\InstalledApp;
use App\Services\Apps\AppException;
use App\Support\Settings;
use Illuminate\Http\Client\Response;
use Illuminate\Support\Collection;
use Throwable;

/**
 * The address records of PK95 Time in PK95 DNS: A (and AAAA) for its DNS name → its server
 * address, created by Core with managed_by "core" and kept in step with the network of PK95
 * Time (GET /api/network). Changing the address moves the records, changing the name moves
 * them to the new name, removing the address or the app removes them. Core remembers which
 * records are its own (setting time_dns_records: {name, ids: {A, AAAA}}): only those are ever
 * changed or deleted. A name that already has an address or alias Core did not create stays
 * as it is; adopt() lets the user hand a plain A/AAAA record of that name over to Core.
 * Switched off together with the other local DNS records (Automatik → automation_dns).
 */
final class TimeDns
{
    public const SETTING = 'time_dns_records';

    public const TTL = 300;

    /**
     * Bring PK95 DNS in line with the network of PK95 Time ($write false: only report).
     *
     * state: ok | missing (only when not writing) | conflict (a record Core did not create) |
     * off (automation off) | no_time | no_name (no DNS name or no address) | no_dns |
     * dns_stopped | error. records per wanted type: state ok | missing | other, found = what
     * PK95 DNS has, adoptable = a single plain record of that type Core may take over.
     *
     * @return array{state: string, name: string, records: array<string, array{value: string, state: string, found: string, adoptable: bool}>, changed: list<string>, message: ?string}
     */
    public static function sync(bool $write = true): array
    {
        $out = ['state' => 'ok', 'name' => '', 'records' => [], 'changed' => [], 'message' => null];
        if (! Settings::get('automation_dns')) {
            return ['state' => 'off'] + $out;
        }
        $time = InstalledApp::query()->where('app_id', 'time')->first();
        if ($time === null) {
            // the app is gone: its records go too
            if ($write) {
                self::forget(self::dnsApp(), $out);
            }

            return ['state' => 'no_time'] + $out;
        }
        if ($time->status !== InstalledApp::RUNNING) {
            return ['state' => 'no_time'] + $out;
        }
        try {
            $response = $time->client()->get('/api/network');
        } catch (AppException $e) {
            return ['state' => 'error', 'message' => $e->getMessage()] + $out;
        }
        if (! $response->successful()) {
            return ['state' => 'error', 'message' => (string) ($response->json('error') ?? "PK95 Time antwortet mit HTTP {$response->status()}.")] + $out;
        }
        $name = rtrim(strtolower(trim((string) $response->json('dns_name'))), '.');
        $ipv4 = trim((string) $response->json('ipv4'));
        $wanted = $ipv4 === '' ? [] : array_filter(['A' => $ipv4, 'AAAA' => trim((string) $response->json('ipv6'))], fn ($v) => $v !== '');
        $out['name'] = $name;

        $dns = self::dnsApp();
        if ($dns === null) {
            return ['state' => InstalledApp::query()->where('app_id', 'dns')->exists() ? 'dns_stopped' : 'no_dns'] + $out;
        }
        $stored = self::stored();
        // the old name (renamed, or no address any more): Core's records there go
        if ($write && $stored['name'] !== '' && ($stored['name'] !== $name || $wanted === [])) {
            self::forget($dns, $out);
            $stored = self::stored();
        }
        if ($name === '' || $wanted === []) {
            return ['state' => 'no_name'] + $out;
        }
        try {
            $client = $dns->client();
            $found = $client->get('/api/records', ['name' => $name]);
            if ($found->status() === 404) {
                return ['state' => 'error', 'message' => 'Diese Version von PK95 DNS kennt noch keine DNS-Einträge. Bitte PK95 DNS aktualisieren.'] + $out;
            }
            self::ok($found);
            $named = collect((array) $found->json())->filter(fn ($r) => is_array($r) && strtolower((string) ($r['name'] ?? '')) === $name)->values();
            $ids = $stored['name'] === $name ? $stored['ids'] : [];
            $cname = $named->first(fn ($r) => ($r['type'] ?? '') === 'CNAME');

            foreach (['A', 'AAAA'] as $type) {
                $ours = self::ours($named, $ids[$type] ?? null, $type);
                $value = $wanted[$type] ?? null;
                if ($value === null) {
                    // no address of this family any more (IPv6 removed)
                    if ($ours !== null && $write) {
                        self::ok($client->delete('/api/records/'.(int) $ours['id']));
                        $out['changed'][] = "{$type} {$name} entfernt";
                    }
                    unset($ids[$type]);

                    continue;
                }
                $record = ['value' => $value, 'state' => 'ok', 'found' => $value, 'adoptable' => false];
                if ($ours !== null) {
                    $ids[$type] = (int) $ours['id'];
                    if (strtolower((string) ($ours['value'] ?? '')) !== strtolower($value)) {
                        if ($write) {
                            self::ok($client->put('/api/records/'.(int) $ours['id'], self::body($name, $type, $value, $ours)));
                            $out['changed'][] = "{$type} {$name} → {$value}";
                        } else {
                            $record = ['state' => 'missing', 'found' => (string) ($ours['value'] ?? '')] + $record;
                        }
                    }
                    $out['records'][$type] = $record;

                    continue;
                }
                unset($ids[$type]);
                $same = $named->filter(fn ($r) => ($r['type'] ?? '') === $type);
                if ($cname !== null) {
                    $record = ['state' => 'other', 'found' => 'CNAME → '.($cname['value'] ?? '?')] + $record;
                } elseif ($same->isNotEmpty()) {
                    $match = $same->contains(fn ($r) => strtolower((string) ($r['value'] ?? '')) === strtolower($value));
                    $record = $match && $same->count() === 1
                        ? ['adoptable' => true] + $record // the right address, but not Core's
                        : ['state' => 'other', 'found' => $same->map(fn ($r) => $r['value'] ?? '?')->implode(', '), 'adoptable' => $same->count() === 1] + $record;
                } elseif ($write) {
                    $created = $client->post('/api/records', self::body($name, $type, $value));
                    self::ok($created);
                    $ids[$type] = (int) $created->json('id');
                    $out['changed'][] = "{$type} {$name} → {$value}";
                } else {
                    $record = ['state' => 'missing', 'found' => ''] + $record;
                }
                $out['records'][$type] = $record;
            }
            if ($write) {
                Settings::put(self::SETTING, ['name' => $ids === [] ? '' : $name, 'ids' => $ids]);
            }
        } catch (Throwable $e) {
            return ['state' => 'error', 'message' => $e->getMessage()] + $out;
        }
        $states = array_column($out['records'], 'state');
        $out['state'] = in_array('other', $states, true) ? 'conflict' : (in_array('missing', $states, true) ? 'missing' : 'ok');

        return $out;
    }

    /**
     * sync() for the scheduler and the saves: a change becomes an event of PK95 Time.
     *
     * @return array{state: string, name: string, records: array<string, array{value: string, state: string, found: string, adoptable: bool}>, changed: list<string>, message: ?string}
     */
    public static function syncAndRecord(): array
    {
        $result = self::sync();
        if ($result['changed'] !== []) {
            AppEvent::record('time', 'core.time.dns', 'info', 'DNS-Eintrag von PK95 Time angepasst',
                'PK95 Core hat in PK95 DNS geändert: '.implode(', ', $result['changed']).'.', ['name' => $result['name']]);
        }

        return $result;
    }

    /**
     * Hand the single A/AAAA record of the name that Core did not create over to Core: it gets
     * the server address and managed_by "core" (TTL, PTR and the switch stay).
     *
     * @return array{state: string, name: string, records: array<string, array{value: string, state: string, found: string, adoptable: bool}>, changed: list<string>, message: ?string}
     */
    public static function adopt(): array
    {
        $result = self::sync(false);
        $dns = self::dnsApp();
        if ($dns === null || $result['name'] === '' || ! in_array($result['state'], ['ok', 'missing', 'conflict'], true)) {
            return $result;
        }
        try {
            $client = $dns->client();
            $found = $client->get('/api/records', ['name' => $result['name']]);
            self::ok($found);
            $named = collect((array) $found->json())->filter(fn ($r) => is_array($r) && strtolower((string) ($r['name'] ?? '')) === $result['name']);
            $stored = self::stored();
            $ids = $stored['name'] === $result['name'] ? $stored['ids'] : [];
            $adopted = [];
            foreach ($result['records'] as $type => $r) {
                $same = $named->filter(fn ($x) => ($x['type'] ?? '') === $type)->values();
                if (! $r['adoptable'] || $same->count() !== 1) {
                    continue;
                }
                $record = $same->first();
                self::ok($client->put('/api/records/'.(int) $record['id'], self::body($result['name'], $type, $r['value'], $record)));
                $ids[$type] = (int) $record['id'];
                $adopted[] = "{$type} {$result['name']} → {$r['value']}";
            }
            Settings::put(self::SETTING, ['name' => $result['name'], 'ids' => $ids]);
        } catch (Throwable $e) {
            return ['state' => 'error', 'message' => $e->getMessage()] + $result;
        }
        $after = self::sync();
        $after['changed'] = [...$adopted, ...$after['changed']];
        if ($after['changed'] !== []) {
            AppEvent::record('time', 'core.time.dns', 'info', 'DNS-Eintrag von PK95 Time angepasst',
                'PK95 Core hat in PK95 DNS übernommen bzw. geändert: '.implode(', ', $after['changed']).'.', ['name' => $after['name']]);
        }

        return $after;
    }

    /**
     * Toast for a result of the buttons (sync, adopt).
     *
     * @param  array{state: string, name: string, records: array<string, array{value: string, state: string, found: string, adoptable: bool}>, changed: list<string>, message: ?string}  $r
     * @return array{kind: string, text: string}
     */
    public static function notice(array $r): array
    {
        $changed = $r['changed'] !== [] ? 'In PK95 DNS geändert: '.implode(', ', $r['changed']).'.' : null;

        return match ($r['state']) {
            'ok' => ['kind' => 'success', 'text' => $changed ?? 'Die DNS-Einträge für '.$r['name'].' sind aktuell.'],
            'conflict' => ['kind' => 'error', 'text' => trim(($changed ?? '').' '.$r['name'].' hat in PK95 DNS einen Eintrag, den Core nicht angelegt hat. Core lässt ihn unverändert.')],
            'off' => ['kind' => 'error', 'text' => 'Lokale DNS-Einträge sind unter Automatik ausgeschaltet.'],
            'no_dns', 'dns_stopped' => ['kind' => 'error', 'text' => 'PK95 DNS läuft gerade nicht.'],
            'no_name' => ['kind' => 'error', 'text' => 'PK95 Time hat keinen DNS-Namen oder keine Adresse.'],
            'no_time' => ['kind' => 'error', 'text' => 'PK95 Time läuft gerade nicht.'],
            default => ['kind' => 'error', 'text' => $r['message'] ?? 'Der Abgleich mit PK95 DNS ist fehlgeschlagen.'],
        };
    }

    /**
     * Record ids Core keeps for PK95 Time (for the badge in PK95 DNS).
     *
     * @return list<int>
     */
    public static function recordIds(): array
    {
        return array_values(self::stored()['ids']);
    }

    /**
     * A record of PK95 DNS is one Core keeps for PK95 Time.
     *
     * @param  array<string, mixed>  $record
     * @param  list<int>  $ids  from recordIds()
     */
    public static function owns(array $record, array $ids): bool
    {
        return ($record['managed_by'] ?? '') === 'core' && in_array((int) ($record['id'] ?? 0), $ids, true);
    }

    public static function dnsApp(): ?InstalledApp
    {
        return InstalledApp::query()->where('app_id', 'dns')->where('status', InstalledApp::RUNNING)->first();
    }

    /** @return array{name: string, ids: array<string, int>} */
    private static function stored(): array
    {
        $s = (array) Settings::get(self::SETTING);

        return ['name' => (string) ($s['name'] ?? ''), 'ids' => array_map('intval', array_filter((array) ($s['ids'] ?? []), 'is_numeric'))];
    }

    /**
     * Core's record of this type: the remembered id, or the single one of that name and type
     * marked as Core's (when the remembered id was lost).
     *
     * @param  Collection<int, array<string, mixed>>  $named
     * @return array<string, mixed>|null
     */
    private static function ours(Collection $named, ?int $id, string $type): ?array
    {
        $core = $named->filter(fn ($r) => ($r['type'] ?? '') === $type && ($r['managed_by'] ?? '') === 'core');
        if ($id !== null) {
            return $core->first(fn ($r) => (int) ($r['id'] ?? 0) === $id);
        }

        return $core->count() === 1 ? $core->first() : null;
    }

    /**
     * Delete Core's remembered records (only those still marked as Core's) and forget them.
     *
     * @param  array{changed: list<string>}  $out
     */
    private static function forget(?InstalledApp $dns, array &$out): void
    {
        $stored = self::stored();
        if ($stored['ids'] === []) {
            if ($stored['name'] !== '') {
                Settings::put(self::SETTING, ['name' => '', 'ids' => []]);
            }

            return;
        }
        if ($dns === null) {
            return; // remembered, the next run removes them
        }
        try {
            $client = $dns->client();
            $found = $client->get('/api/records', ['name' => $stored['name']]);
            self::ok($found);
            foreach ((array) $found->json() as $r) {
                if (is_array($r) && in_array((int) ($r['id'] ?? 0), $stored['ids'], true) && ($r['managed_by'] ?? '') === 'core') {
                    self::ok($client->delete('/api/records/'.(int) $r['id']));
                    $out['changed'][] = ($r['type'] ?? '?')." {$stored['name']} entfernt";
                }
            }
            Settings::put(self::SETTING, ['name' => '', 'ids' => []]);
        } catch (Throwable) {
            // stays remembered, the next run tries again
        }
    }

    /**
     * @param  array<string, mixed>|null  $existing  record whose TTL, PTR and switch stay
     * @return array<string, mixed>
     */
    private static function body(string $name, string $type, string $value, ?array $existing = null): array
    {
        return ['name' => $name, 'type' => $type, 'value' => $value, 'ttl' => (int) ($existing['ttl'] ?? self::TTL),
            'ptr' => (bool) ($existing['ptr'] ?? false), 'enabled' => (bool) ($existing['enabled'] ?? true), 'managed_by' => 'core'];
    }

    private static function ok(Response $response): void
    {
        if (! $response->successful()) {
            $fields = (array) $response->json('fields');

            throw new AppException((string) (reset($fields) ?: ($response->json('error') ?? "PK95 DNS antwortet mit HTTP {$response->status()}.")));
        }
    }
}
