<?php

namespace App\Modules\Time\Concerns;

use App\Http\Support\Format;
use App\Models\InstalledApp;
use App\Modules\Concerns\TalksToApp;
use App\Modules\Proxy\Overview as ProxyOverview;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Cache;
use Throwable;

/**
 * Shared by the PK95 Time pages: the German labels of the states, the presets (GET
 * /api/sources/presets, static per app version, cached), formatting of clock values (offsets in
 * ms with sign, ppm, reach) and the two small charts of GET /api/stats.
 */
trait TimePage
{
    use TalksToApp;

    public InstalledApp $installedApp;

    /** sync.state → label, tone */
    public const SYNC_STATES = [
        'starting' => ['Startet', 'blue'],
        'synced' => ['Synchron', 'green'],
        'local' => ['Lokale Uhr', 'amber'],
        'unsynced' => ['Nicht synchron', 'rose'],
    ];

    /** server.state → label, tone */
    public const SERVER_STATES = [
        'serving' => ['Antwortet', 'green'],
        'port_in_use' => ['Port 123 belegt', 'rose'],
        'ip_missing' => ['Adresse fehlt', 'rose'],
        'ip_conflict' => ['Adresse doppelt vergeben', 'rose'],
        'unconfigured' => ['Nicht eingerichtet', 'amber'],
        'disabled' => ['Ausgeschaltet', 'gray'],
    ];

    /** source state → label, tone */
    public const SOURCE_STATES = [
        'ok' => ['Erreichbar', 'green'],
        'pending' => ['Wartet auf Antwort', 'blue'],
        'unreachable' => ['Nicht erreichbar', 'rose'],
        'nts_failed' => ['NTS fehlgeschlagen', 'rose'],
        'disabled' => ['Ausgeschaltet', 'gray'],
    ];

    /** state of one server of a source (chrony's selection) → label, tone */
    public const SERVER_LIVE_STATES = [
        'selected' => ['Ausgewählt', 'green'],
        'candidate' => ['Kandidat', 'blue'],
        'outlier' => ['Ausreißer', 'amber'],
        'falseticker' => ['Falschläufer', 'rose'],
        'unusable' => ['Unbrauchbar', 'gray'],
        'unreachable' => ['Nicht erreichbar', 'rose'],
    ];

    public const CHRONYD_STATES = ['running' => 'läuft', 'starting' => 'startet', 'restarting' => 'startet neu', 'stopped' => 'gestoppt', 'backup' => 'angehalten (Sicherung)'];

    public const LEAP = ['normal' => 'keine', 'insert' => 'wird eingefügt', 'delete' => 'wird entfernt', 'unsynchronised' => 'unbekannt'];

    public const KINDS = ['preset' => 'Vorlage', 'pool' => 'Pool', 'server' => 'Server'];

    public const IP_MODES = [
        'managed' => 'PK95 Time legt die Adresse selbst an (empfohlen)',
        'existing' => 'Adresse ist im LXC schon eingerichtet (z. B. net1)',
    ];

    /** warning code → the page that deals with it (none: only the message) */
    public const WARNING_PAGES = [
        'ip_missing' => 'settings', 'ip_conflict' => 'settings',
        'unsynced' => 'sources', 'local' => 'sources', 'source_unreachable' => 'sources', 'few_sources' => 'sources', 'mixed_smear' => 'sources',
    ];

    public const PAGE_LINKS = ['settings' => 'Zu den Einstellungen', 'sources' => 'Zu den Zeitquellen', 'overview' => 'Zur Übersicht'];

    /** GET /api/stats ranges */
    public const RANGES = ['24h' => '24 Stunden', '7d' => '7 Tage', '30d' => '30 Tage', '90d' => '90 Tage'];

    public const TONES = [
        'green' => 'bg-green-100 text-green-800 dark:bg-green-900/60 dark:text-green-100',
        'blue' => 'bg-cerulean-100 text-cerulean-800 dark:bg-cerulean-900/60 dark:text-cerulean-100',
        'amber' => 'bg-amber-100 text-amber-900 dark:bg-amber-900/60 dark:text-amber-100',
        'rose' => 'bg-rose-100 text-rose-800 dark:bg-rose-900/60 dark:text-rose-100',
        'gray' => 'bg-gray-100 text-gray-700 dark:bg-gray-700 dark:text-gray-200',
    ];

    /** the presets are static per app version */
    public const PRESETS_TTL = 3600;

    /**
     * The presets of GET /api/sources/presets keyed by id, and the reason when they failed.
     *
     * @return array{0: array<string, array<string, mixed>>, 1: ?string}
     */
    protected function presets(): array
    {
        $key = 'time.presets.'.$this->installedApp->id.'.'.($this->installedApp->version ?? '');
        if (is_array($cached = Cache::get($key))) {
            return [$cached, null];
        }
        [$list, $error] = $this->load('/api/sources/presets');
        if (! is_array($list)) {
            return [[], $error];
        }
        $presets = [];
        foreach ($list as $p) {
            if (is_array($p) && ($p['id'] ?? '') !== '') {
                $presets[(string) $p['id']] = $p;
            }
        }
        Cache::put($key, $presets, self::PRESETS_TTL);

        return [$presets, null];
    }

    /** Toast after a successful write. */
    protected function done(string $text): void
    {
        $this->dispatch('notice', kind: 'success', text: $text);
    }

    // --- formatting ----------------------------------------------------------------------

    /**
     * @return array{0: string, 1: string} label, tone classes
     */
    public static function badge(array $map, string $state): array
    {
        [$label, $tone] = $map[$state] ?? [$state === '' ? '–' : $state, 'gray'];

        return [$label, self::TONES[$tone]];
    }

    /** Unix milliseconds → "14.11.2026, 08:14", "–" for 0. */
    public static function when(int|float|null $ms): string
    {
        return $ms ? Format::fromMs((int) $ms)->format('d.m.Y, H:i') : '–';
    }

    /** Unix milliseconds → "vor 5 Minuten", "–" for 0. */
    public static function ago(int|float|null $ms): string
    {
        return $ms ? Format::fromMs((int) $ms)->locale('de')->diffForHumans() : '–';
    }

    /** "0,412 ms", "12,3 ms", "1,52 s" without sign; sub-millisecond values keep three decimals */
    public static function ms(float $ms): string
    {
        $abs = abs($ms);

        return match (true) {
            $abs < 1 => number_format($abs, 3, ',', '.').' ms',
            $abs < 10 => number_format($abs, 2, ',', '.').' ms',
            $abs < 1000 => number_format($abs, 1, ',', '.').' ms',
            $abs < 60000 => number_format($abs / 1000, 2, ',', '.').' s',
            default => intdiv((int) round($abs / 1000), 60).' min '.((int) round($abs / 1000) % 60).' s',
        };
    }

    /** "+0,412 ms" / "−1,20 ms", "–" for null */
    public static function signedMs(mixed $ms): string
    {
        if (! is_numeric($ms)) {
            return '–';
        }

        return ((float) $ms < 0 ? '−' : '+').self::ms((float) $ms);
    }

    /** "−12,304 ppm" */
    public static function ppm(mixed $ppm): string
    {
        if (! is_numeric($ppm)) {
            return '–';
        }

        return ((float) $ppm < 0 ? '−' : '').number_format(abs((float) $ppm), 3, ',', '.').' ppm';
    }

    /** "33 s", "17 min", "2 h", "3 Tage" for a number of seconds */
    public static function seconds(int|float $seconds): string
    {
        $s = (int) round($seconds);

        return match (true) {
            $s < 120 => $s.' s',
            $s < 7200 => intdiv($s, 60).' min',
            $s < 172800 => intdiv($s, 3600).' h',
            default => intdiv($s, 86400).' Tage',
        };
    }

    /** last_rx_s of a server: null while it never answered */
    public static function lastRx(mixed $seconds): string
    {
        return is_numeric($seconds) ? 'vor '.self::seconds((float) $seconds) : 'noch keine Antwort';
    }

    /**
     * The 8-bit reach register as 8 booleans, oldest poll first (bit 7) to the newest (bit 0).
     *
     * @return list<bool>
     */
    public static function reachBits(int $reach): array
    {
        $bits = [];
        for ($i = 7; $i >= 0; $i--) {
            $bits[] = (bool) (($reach >> $i) & 1);
        }

        return $bits;
    }

    /** "6 von 8" answered polls */
    public static function reachLabel(int $reach): string
    {
        return count(array_filter(self::reachBits($reach))).' von 8 letzten Abfragen beantwortet';
    }

    /**
     * The app clock ("now" of /api/status) minus Core's clock in ms when it was read; null
     * without a usable value.
     */
    public static function skew(mixed $now, ?int $readAtMs = null): ?int
    {
        if (! is_string($now) || $now === '') {
            return null;
        }
        try {
            return Carbon::parse($now)->getTimestampMs() - ($readAtMs ?? now()->getTimestampMs());
        } catch (Throwable) {
            return null;
        }
    }

    // --- charts --------------------------------------------------------------------------

    /** Axis label of a point: the time of day for 24 h, else the date. */
    public static function pointLabel(int $ms, string $range): string
    {
        return Format::fromMs($ms)->format($range === '24h' ? 'H:i' : 'd.m.');
    }

    /** Tooltip of a point: "08.12. 14:05" (hourly and finer), "08.12.2026" (daily). */
    public static function pointTip(int $ms, string $range): string
    {
        return Format::fromMs($ms)->format($range === '90d' ? 'd.m.Y' : 'd.m. H:i');
    }

    /**
     * Geometry of the offset line (offset_ms over time, the axis includes 0): grid, x labels, the
     * path and per point a hover band.
     *
     * @param  list<array<string, mixed>>  $points  "offset" of GET /api/stats
     * @return array<string, mixed>
     */
    public static function offsetChart(array $points, string $range, int $width = 1000, int $height = 220): array
    {
        $m = ['top' => 8, 'right' => 4, 'bottom' => 22, 'left' => 62];
        $plotW = $width - $m['left'] - $m['right'];
        $plotH = $height - $m['top'] - $m['bottom'];
        $values = array_map(fn ($p) => (float) ($p['offset_ms'] ?? 0), $points);
        $lo = min(0.0, ...($values ?: [0.0]));
        $hi = max(0.0, ...($values ?: [0.0]));
        $step = self::niceStep(max($hi - $lo, 0.001), 4);
        $lo = floor($lo / $step) * $step;
        $hi = max($lo + $step, ceil($hi / $step) * $step);
        $y = fn (float $v) => $m['top'] + $plotH - ($v - $lo) / ($hi - $lo) * $plotH;
        $n = max(1, count($points));
        $slot = $plotW / $n;

        $grid = [];
        for ($v = $lo; $v <= $hi + $step / 1000; $v += $step) {
            $grid[] = ['y' => round($y($v), 1) + 0.5, 'label' => self::signedMs(abs($v) < $step / 1000 ? 0 : $v), 'base' => abs($v) < $step / 1000];
        }
        $every = max(1, (int) ceil($n / max(1, floor($plotW / 90))));
        $labels = [];
        $dots = [];
        $path = '';
        foreach ($points as $i => $p) {
            $x = round($m['left'] + $slot * $i + $slot / 2, 1);
            $py = round($y((float) ($p['offset_ms'] ?? 0)), 1);
            $path .= ($i === 0 ? 'M' : 'L').$x.' '.$py;
            if ($i % $every === 0) {
                $labels[] = ['x' => $x, 'text' => self::pointLabel((int) ($p['at'] ?? 0), $range)];
            }
            $dots[] = ['x' => $x, 'y' => $py, 'band' => ['x' => round($m['left'] + $slot * $i, 1), 'w' => round($slot, 1)], 'p' => $p,
                'bad' => in_array($p['state'] ?? 'synced', ['local', 'unsynced'], true)];
        }

        return ['width' => $width, 'height' => $height, 'm' => $m, 'plotH' => $plotH, 'grid' => $grid, 'labels' => $labels, 'path' => $path, 'dots' => $dots];
    }

    /**
     * Geometry of the requests bars (answered and dropped stacked) per point.
     *
     * @param  list<array<string, mixed>>  $points  "requests" of GET /api/stats
     * @return array<string, mixed>
     */
    public static function requestsChart(array $points, string $range, int $width = 1000, int $height = 200): array
    {
        $m = ['top' => 8, 'right' => 4, 'bottom' => 22, 'left' => 52];
        $plotW = $width - $m['left'] - $m['right'];
        $plotH = $height - $m['top'] - $m['bottom'];
        $max = max(0, ...(array_map(fn ($p) => (int) ($p['requests'] ?? 0), $points) ?: [0]));
        $step = self::niceStep((float) $max, 3);
        $top = max($step, ceil($max / $step) * $step);
        $y = fn (float $v) => $m['top'] + $plotH - ($v / $top) * $plotH;
        $n = max(1, count($points));
        $slot = $plotW / $n;
        $barW = min(24, max(1, $slot - ($slot > 6 ? 2 : 0.5)));

        $grid = [];
        for ($v = 0; $v <= $top + 0.001; $v += $step) {
            $grid[] = ['y' => round($y($v), 1) + 0.5, 'label' => self::compact($v), 'base' => $v == 0];
        }
        $every = max(1, (int) ceil($n / max(1, floor($plotW / 90))));
        $labels = [];
        $bars = [];
        foreach ($points as $i => $p) {
            if ($i % $every === 0) {
                $labels[] = ['x' => round($m['left'] + $slot * $i + $slot / 2, 1), 'text' => self::pointLabel((int) ($p['at'] ?? 0), $range)];
            }
            $requests = max(0, (int) ($p['requests'] ?? 0));
            $dropped = min($requests, max(0, (int) ($p['dropped'] ?? 0)));
            $x = round($m['left'] + $slot * $i + ($slot - $barW) / 2, 1);
            $segs = [];
            if ($requests - $dropped > 0) {
                $segs[] = ['key' => 'answered', 'x' => $x, 'y' => round($y($requests - $dropped), 1), 'h' => round(max(1, $y(0) - $y($requests - $dropped)), 1)];
            }
            if ($dropped > 0) {
                $segs[] = ['key' => 'dropped', 'x' => $x, 'y' => round($y($requests), 1), 'h' => round(max(1, $y($requests - $dropped) - $y($requests)), 1)];
            }
            $bars[] = ['band' => ['x' => round($m['left'] + $slot * $i, 1), 'w' => round($slot, 1)], 'w' => round($barW, 1), 'segs' => $segs, 'p' => $p];
        }

        return ['width' => $width, 'height' => $height, 'm' => $m, 'plotH' => $plotH, 'grid' => $grid, 'labels' => $labels, 'bars' => $bars];
    }

    /** a nice axis step (Proxy's), also below 1 for sub-millisecond offsets */
    private static function niceStep(float $span, int $ticks): float
    {
        if ($span >= 1) {
            return ProxyOverview::niceStep($span, $ticks);
        }
        $raw = $span / $ticks;
        $pow = 10 ** floor(log10($raw));
        $n = $raw / $pow;

        return ($n <= 1 ? 1 : ($n <= 2 ? 2 : ($n <= 5 ? 5 : 10))) * $pow;
    }

    /** 41230 → "41.230", 1.2e6 → "1,2 Mio." */
    public static function compact(int|float $n): string
    {
        return $n >= 1e6 ? number_format($n / 1e6, 1, ',', '.').' Mio.' : number_format($n, 0, ',', '.');
    }
}
