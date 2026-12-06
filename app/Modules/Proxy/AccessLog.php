<?php

namespace App\Modules\Proxy;

use App\Http\Support\Format;
use App\Models\InstalledApp;
use App\Modules\Concerns\LoadsLazily;
use App\Modules\Concerns\TalksToApp;
use App\Services\Apps\AppException;
use App\Services\Updates\UpdateService;
use App\Support\Settings;
use Illuminate\Support\Carbon;
use Livewire\Attributes\Locked;
use Livewire\Attributes\Url;
use Livewire\Component;

/**
 * PK95 Proxy: live access log with filters (host, status, IP, country, path, bots, clients)
 * and details per request. Live mode reloads the newest entries every two seconds.
 *
 * Filters are set on the page too (host, status, HTTP version, country, IP, client, path as
 * substring or exact, referrer, bots, range or day), all in the URL and shown as removable chips.
 * Suggestions come from /api/stats of the chosen range (its top lists), free input is allowed.
 * The columns of the table are chosen per user (users.preferences, COLUMNS_PREFERENCE); on small
 * screens the columns beyond the first ones move into a second line per entry.
 *
 * The entries of the overview's top lists link here with an exact filter (proto, referer, path:
 * PK95 Proxy 1.10.2; older versions ignore them, so the overview only links them from that version
 * on) and the start of the overview's range as "from" (open end, so live mode keeps working).
 *
 * Clients (e.g. "Uptime-Monitor") can be hidden or shown alone. The panel filters them
 * (exclude_client / client on /api/requests), never this page: filtering loaded rows here
 * would break the paging. PK95 Proxy before 1.3.0 does not know the parameters (and ignores
 * them), so the filter is only offered when GET /api/requests/clients answers. The panel takes
 * at most 100 exclude_client values and also splits them at commas; Core sends at most
 * MAX_HIDDEN and refuses names with a comma.
 */
class AccessLog extends Component
{
    use LoadsLazily;
    use TalksToApp;

    public const PLACEHOLDER = [['header', 'Zugriffe', 1], ['filters', 5], ['table', 12, 6]];

    /** read from the page URL in the first request (LoadsLazily) */
    public const QUERY = ['hide'];

    public InstalledApp $installedApp;

    #[Url]
    public string $host = '';

    #[Url]
    public string $status = '';

    #[Url]
    public string $ip = '';

    #[Url]
    public string $country = '';

    #[Url]
    public string $q = '';

    #[Url(as: 'hide_bots')]
    public bool $hideBots = false;

    /** Only this client (exact name). */
    #[Url]
    public string $client = '';

    /** @var list<string> hidden clients; also kept in the setting HIDDEN_SETTING */
    #[Url(as: 'hide')]
    public array $hidden = [];

    /** one local day (YYYY-MM-DD), sent as from/to; PK95 Proxy 1.5.0 and newer */
    #[Url]
    public string $day = '';

    /** start of a time range in UTC ms with an open end (the range of the overview); same version as $day */
    #[Url(except: '')]
    public string $from = '';

    /** exact HTTP version, e.g. "HTTP/3.0" (PK95 Proxy 1.10.2) */
    #[Url(except: '')]
    public string $proto = '';

    /** exact referrer (PK95 Proxy 1.10.2) */
    #[Url(except: '')]
    public string $referer = '';

    /** exact path; "q" is the substring search (PK95 Proxy 1.10.2) */
    #[Url(except: '')]
    public string $path = '';

    /** a rolling range (key of Overview::RANGES), sent as from = now − range; '' = all */
    #[Url(except: '')]
    public string $range = '';

    /** the path field searches exactly (path) instead of as substring (q) */
    public bool $pathExact = false;

    /** @var list<string> shown columns (keys of COLUMNS), per user */
    #[Locked]
    public array $columns = [];

    /** @var array<string, list<array{key: string, count: int}>> top lists of /api/stats as suggestions */
    #[Locked]
    public array $suggest = [];

    /** For which range, host/bot filter and minute the suggestions were loaded. */
    #[Locked]
    public string $suggestKey = '';

    public const DAY_FILTER = '1.5.0';

    public const CLIENT_FILTER = '1.3.0';

    public const EXACT_FILTERS = '1.10.2';

    /** filters with a chip that clearFilter() removes */
    public const CHIP_FILTERS = ['host', 'status', 'proto', 'country', 'ip', 'client', 'q', 'path', 'referer', 'hideBots', 'range', 'from', 'day'];

    /** HTTP versions always offered (the stats of the range add others) */
    public const PROTOS = ['HTTP/1.0', 'HTTP/1.1', 'HTTP/2.0', 'HTTP/3.0'];

    /**
     * Columns of the table in their fixed order: key => [label, shown by default, kept in the
     * first line on small screens]. The defaults are the columns of the table before the choice.
     */
    public const COLUMNS = [
        'time' => ['Zeit', true, true],
        'status' => ['Status', true, true],
        'method' => ['Methode', true, false],
        'host' => ['Host', true, false],
        'path' => ['Pfad', true, true],
        'proto' => ['HTTP-Version', false, false],
        'ip' => ['IP-Adresse', true, false],
        'country' => ['Land', false, false],
        'client' => ['Client', true, false],
        'bot' => ['Bot', false, false],
        'ua' => ['User-Agent', false, false],
        'referer' => ['Verweis', false, false],
        'bytes' => ['Größe', true, false],
        'bytes_in' => ['Upload', false, false],
        'duration' => ['Dauer', true, false],
        'page' => ['Seitenaufruf', false, false],
    ];

    public const COLUMNS_PREFERENCE = 'proxy_log_columns';

    public bool $live = true;

    /** Number of entries shown ("Ältere laden" adds 100, the panel answers at most 500). */
    public int $limit = 100;

    /** Highest id seen before the last refresh: newer rows are highlighted. */
    public int $seen = 0;

    /** @var list<int> rows whose details are open */
    public array $open = [];

    /** null = not asked yet; false = this Proxy has no client filter (older version). */
    #[Locked]
    public ?bool $clientFilter = null;

    /** @var list<array{client: string, count: int}> clients of the last 24 h, most first */
    #[Locked]
    public array $clients = [];

    /** For which host/bot filter and minute the client list was loaded (reloaded every 60 s). */
    #[Locked]
    public string $clientsKey = '';

    public const STATUSES = ['' => 'Alle Status', '2xx' => '2xx Erfolg', '3xx' => '3xx Weiterleitung', '4xx' => '4xx Client-Fehler', '5xx' => '5xx Server-Fehler'];

    public const HIDDEN_SETTING = 'proxy_log_hidden_clients';

    public const MAX_HIDDEN = 20;

    public function mount(): void
    {
        // the URL wins (a shared link); without it the last choice comes back
        if (! $this->inUrl('hide')) {
            $this->hidden = self::clean((array) Settings::get(self::HIDDEN_SETTING));
        }
        if (preg_match('/^\d{4}-\d{2}-\d{2}$/', $this->day) !== 1) {
            $this->day = '';
        }
        // a day is a closed range of its own; a rolling range beats a fixed start
        if (! isset(Overview::RANGES[$this->range]) || $this->day !== '') {
            $this->range = '';
        }
        if (preg_match('/^[1-9]\d{0,15}$/', $this->from) !== 1 || $this->day !== '' || $this->range !== '') {
            $this->from = '';
        }
        $this->pathExact = $this->path !== '';
        $this->columns = self::columnsOf(auth()->user()?->preference(self::COLUMNS_PREFERENCE));
    }

    /** @return list<string> the default columns */
    public static function defaultColumns(): array
    {
        return array_keys(array_filter(self::COLUMNS, fn ($c) => $c[1]));
    }

    /**
     * Valid columns of a stored choice in the fixed order; nothing valid → the defaults.
     *
     * @return list<string>
     */
    public static function columnsOf(mixed $stored): array
    {
        $keys = array_values(array_intersect(array_keys(self::COLUMNS), is_array($stored) ? $stored : []));

        return $keys ?: self::defaultColumns();
    }

    public function toggleColumn(string $key): void
    {
        if (! isset(self::COLUMNS[$key])) {
            return;
        }
        $shown = in_array($key, $this->columns, true);
        if ($shown && count($this->columns) === 1) {
            $this->dispatch('notice', kind: 'error', text: 'Mindestens eine Spalte bleibt sichtbar.');

            return;
        }
        $this->columns = self::columnsOf($shown ? array_diff($this->columns, [$key]) : [...$this->columns, $key]);
        auth()->user()?->setPreference(self::COLUMNS_PREFERENCE, $this->columns);
    }

    public function resetColumns(): void
    {
        $this->columns = self::defaultColumns();
        auth()->user()?->setPreference(self::COLUMNS_PREFERENCE, null);
    }

    /** "Zeitraum": a rolling range or "all" (no time filter); a day or fixed start goes. */
    public function setRange(string $range): void
    {
        $this->range = isset(Overview::RANGES[$range]) ? $range : '';
        $this->day = '';
        $this->from = '';
        $this->updated('range');
    }

    /** The path field switches between substring (q) and exact (path); the text moves along. */
    public function setPathExact(bool $exact): void
    {
        if ($exact === $this->pathExact) {
            return;
        }
        $this->pathExact = $exact;
        [$this->q, $this->path] = $exact ? ['', trim($this->q)] : [$this->path, ''];
        $this->updated('q');
    }

    /**
     * Whether the installed PK95 Proxy has a feature of version $min. A build without a version
     * number ("dev") counts as new enough: unknown, so no hint and no missing link.
     */
    public static function supports(InstalledApp $app, string $min): bool
    {
        $version = (string) $app->version;

        return ! UpdateService::isVersion($version) || version_compare(ltrim($version, 'v'), $min, '>=');
    }

    public function clearFilter(string $key): void
    {
        if (in_array($key, self::CHIP_FILTERS, true)) {
            $this->{$key} = $key === 'hideBots' ? false : '';
            $this->updated($key);
        }
    }

    public function clearAllFilters(): void
    {
        foreach (self::CHIP_FILTERS as $key) {
            $this->{$key} = $key === 'hideBots' ? false : '';
        }
        $this->pathExact = false;
        $this->updated('host');
    }

    /** Number of set filters (the "Filter (n)" button on small screens). */
    public function activeFilters(): int
    {
        return count(array_filter(self::CHIP_FILTERS, fn ($k) => $this->{$k} !== '' && $this->{$k} !== false)) + count($this->hidden);
    }

    public function clearDay(): void
    {
        $this->day = '';
        $this->updated('day');
    }

    /**
     * Hide a client in the remembered list (from another page, e.g. the visitors of a day).
     * Same rules as hideClient(); returns the reason when it is not possible.
     */
    public static function hideRemembered(string $name): ?string
    {
        $name = self::name($name);
        $hidden = self::clean((array) Settings::get(self::HIDDEN_SETTING));
        if ($name === '' || in_array($name, $hidden, true)) {
            return null;
        }
        if (str_contains($name, ',')) {
            return "„{$name}“ enthält ein Komma und lässt sich deshalb nicht ausblenden.";
        }
        if (count($hidden) >= self::MAX_HIDDEN) {
            return 'Höchstens '.self::MAX_HIDDEN.' Clients lassen sich ausblenden.';
        }
        Settings::put(self::HIDDEN_SETTING, [...$hidden, $name]);

        return null;
    }

    public function updated(string $property): void
    {
        if ($property === 'country') {
            $this->country = mb_strtoupper(trim($this->country));
        }
        if ($property === 'day') {
            if (preg_match('/^\d{4}-\d{2}-\d{2}$/', $this->day) !== 1) {
                $this->day = '';
            }
            if ($this->day !== '') {
                [$this->range, $this->from] = ['', ''];
            }
        }
        if (in_array($property, ['host', 'status', 'ip', 'country', 'q', 'hideBots', 'client', 'hidden', 'day', 'from', 'proto', 'referer', 'path', 'range'], true)) {
            $this->limit = 100;
            $this->open = [];
        }
    }

    public function toggleLive(): void
    {
        $this->live = ! $this->live;
    }

    public function older(): void
    {
        $this->limit = min(500, $this->limit + 100);
    }

    public function toggle(int $id): void
    {
        $this->open = in_array($id, $this->open, true) ? array_values(array_diff($this->open, [$id])) : [...$this->open, $id];
    }

    public function filterBy(string $key, string $value): void
    {
        if (in_array($key, ['ip', 'host'], true)) {
            $this->{$key} = $value;
            $this->updated($key);
        }
    }

    public function clearCountry(): void
    {
        $this->country = '';
        $this->updated('country');
    }

    public function hideClient(string $name): void
    {
        $name = self::name($name);
        if ($name === '' || in_array($name, $this->hidden, true)) {
            return;
        }
        // the panel splits exclude_client at commas too: such a name would never match
        if (str_contains($name, ',')) {
            $this->dispatch('notice', kind: 'error', text: "„{$name}“ enthält ein Komma und lässt sich deshalb nicht ausblenden.");

            return;
        }
        if (count($this->hidden) >= self::MAX_HIDDEN) {
            $this->dispatch('notice', kind: 'error', text: 'Höchstens '.self::MAX_HIDDEN.' Clients lassen sich ausblenden.');

            return;
        }
        $this->setHidden([...$this->hidden, $name]);
        if ($this->client === $name) {
            $this->client = '';
        }
    }

    /** The multi-select (wire:model.live="hidden") changed the list: same rules as hideClient(). */
    public function updatedHidden(): void
    {
        $names = self::clean((array) $this->hidden);
        $comma = array_values(array_filter($names, fn ($n) => str_contains($n, ',')));
        if ($comma) {
            $this->dispatch('notice', kind: 'error', text: "„{$comma[0]}“ enthält ein Komma und lässt sich deshalb nicht ausblenden.");
        }
        if (count((array) $this->hidden) > self::MAX_HIDDEN) {
            $this->dispatch('notice', kind: 'error', text: 'Höchstens '.self::MAX_HIDDEN.' Clients lassen sich ausblenden.');
        }
        $this->setHidden(array_values(array_diff($names, $comma)));
        if (in_array($this->client, $this->hidden, true)) {
            $this->client = '';
        }
    }

    public function showClient(string $name): void
    {
        $this->setHidden(array_values(array_diff($this->hidden, [$name])));
    }

    public function showAllClients(): void
    {
        $this->setHidden([]);
    }

    public function onlyClient(string $name): void
    {
        $this->client = self::name($name);
        $this->updated('client');
    }

    public function clearClient(): void
    {
        $this->client = '';
        $this->updated('client');
    }

    public function render()
    {
        $this->loadClients();
        $filter = $this->clientFilter === true;

        $query = http_build_query(array_filter([
            'host' => $this->host, 'status' => $this->status, 'ip' => trim($this->ip), 'country' => $this->country,
            'q' => $this->q, 'hide_bots' => $this->hideBots ? '1' : null, 'limit' => $this->limit,
            'client' => $filter ? $this->client : null,
            'proto' => $this->proto, 'referer' => $this->referer, 'path' => $this->path,
        ], fn ($v) => $v !== '' && $v !== null), '', '&', PHP_QUERY_RFC3986);
        // repeated key, not "a,b": client names may contain commas
        foreach ($filter ? $this->hidden : [] as $name) {
            $query .= ($query === '' ? '' : '&').'exclude_client='.rawurlencode($name);
        }
        // a local day: [midnight, next midnight) in ms; older panels ignore it (hint in the view)
        if ($this->day !== '') {
            $start = Carbon::parse($this->day, Format::timezone())->startOfDay();
            $query .= ($query === '' ? '' : '&').'from='.$start->getTimestampMs().'&to='.$start->copy()->addDay()->getTimestampMs();
        } elseif ($this->from !== '' || $this->range !== '') {
            $from = $this->range !== '' ? now()->getTimestampMs() - self::rangeMs($this->range) : $this->from;
            $query .= ($query === '' ? '' : '&').'from='.$from;
        }
        [$rows, $error] = $this->load('/api/requests', $query);
        $rows = is_array($rows) ? $rows : [];
        [$hosts] = $this->load('/api/hosts');
        $this->loadSuggestions();
        // configured hosts, then hosts of the range that are not configured (e.g. scanners)
        $domains = collect(is_array($hosts) ? $hosts : [])->flatMap(fn ($h) => $h['domains'])->unique()->sort()
            ->merge(collect($this->suggest['hosts'] ?? [])->pluck('key'))->filter()->unique()->values()->all();
        if ($this->host !== '' && ! in_array($this->host, $domains, true)) {
            array_unshift($domains, $this->host);
        }

        $seen = $this->seen;
        $this->seen = max($seen, (int) ($rows[0]['id'] ?? 0));
        // the classes, then the codes of the range (most first), then a code from the URL
        $statuses = self::STATUSES;
        foreach ($this->suggest['statuses'] ?? [] as $st) {
            $statuses[$st['key']] ??= 'Status '.$st['key'];
        }
        if ($this->status !== '' && ! isset($statuses[$this->status])) {
            $statuses[$this->status] = 'Status '.$this->status;
        }
        $protos = collect(self::PROTOS)->merge(collect($this->suggest['protos'] ?? [])->pluck('key'))
            ->push($this->proto)->filter()->unique()->sort()->values()->all();
        $exact = self::supports($this->installedApp, self::EXACT_FILTERS);

        return view('modules.proxy.log', [
            'rows' => $rows,
            'fresh' => $seen,
            'domains' => $domains,
            'statuses' => $statuses,
            'more' => count($rows) >= $this->limit && $this->limit < 500,
            'loadError' => $error,
            // the day filter needs PK95 Proxy 1.5.0; an older one would show every day (a dev build: unknown, no hint)
            'dayUnsupported' => ($this->day !== '' || $this->from !== '' || $this->range !== '') && ! self::supports($this->installedApp, self::DAY_FILTER),
            'exactSupported' => $exact,
            'protos' => $protos,
            'counts' => collect($this->suggest)->map(fn ($list) => collect($list)->pluck('count', 'key')->all())->all(),
            'activeFilters' => $this->activeFilters(),
            // proto, referer and path need PK95 Proxy 1.10.2; an older one shows every request
            'exactUnsupported' => ($this->proto !== '' || $this->referer !== '' || $this->path !== '') && ! self::supports($this->installedApp, self::EXACT_FILTERS),
            'clientFilter' => $filter,
            // names to pick: the panel's list, plus the clients of the rows on screen
            'clientNames' => collect($this->clients)->pluck('client')
                ->merge(collect($rows)->pluck('client'))->map(fn ($c) => self::name((string) $c))->filter()->unique()
                ->reject(fn ($c) => in_array($c, $this->hidden, true))->values()->all(),
            'clientCounts' => $counts = collect($this->clients)->mapWithKeys(fn ($c) => [$c['client'] => $c['count']])->all(),
            // the multi-select also lists the hidden ones (to show them again)
            'clientOptions' => collect($this->clients)->pluck('client')->merge(collect($rows)->pluck('client'))->merge($this->hidden)
                ->map(fn ($c) => self::name((string) $c))->filter()->unique()->values()
                ->map(fn ($c) => ['value' => $c, 'label' => $c, 'hint' => isset($counts[$c]) ? Fmt::num($counts[$c]) : null])->all(),
        ]);
    }

    // ------------------------------------------------------------------------------------

    public static function rangeMs(string $range): int
    {
        return match ($range) {
            '1h' => 3_600_000, '24h' => 86_400_000, '7d' => 7 * 86_400_000, '30d' => 30 * 86_400_000, default => 0,
        };
    }

    /**
     * Top lists of /api/stats as suggestions for the filter fields: for the chosen range (else
     * 24 h), host and bot filter; reloaded at most once a minute (the page polls every 2 s).
     * A failed load keeps the last lists.
     */
    private function loadSuggestions(): void
    {
        $range = $this->range !== '' ? $this->range : '24h';
        $key = $range.'|'.$this->host.'|'.($this->hideBots ? '1' : '0').'|'.intdiv(now()->getTimestamp(), 60);
        if ($this->suggestKey === $key) {
            return;
        }
        $this->suggestKey = $key;
        [$d] = $this->load('/api/stats', array_filter(['range' => $range, 'host' => $this->host, 'hide_bots' => $this->hideBots ? '1' : null]),
            Overview::statsTimeout($range));
        if (! is_array($d)) {
            return;
        }
        $this->suggest = [];
        foreach (['hosts', 'paths', 'ips', 'countries', 'clients', 'protos', 'statuses', 'referers'] as $list) {
            $this->suggest[$list] = collect((array) ($d[$list] ?? []))
                ->filter(fn ($it) => is_array($it) && is_scalar($it['key'] ?? null) && (string) $it['key'] !== '')
                ->map(fn ($it) => ['key' => mb_substr((string) $it['key'], 0, 500), 'count' => (int) ($it['count'] ?? 0)])
                ->take(50)->values()->all();
        }
    }

    /** @param list<string> $names */
    private function setHidden(array $names): void
    {
        $this->hidden = self::clean($names);
        Settings::put(self::HIDDEN_SETTING, $this->hidden);
        $this->updated('hidden');
    }

    /**
     * The panel's client list (last 24 h) also tells whether it can filter by client at all:
     * 404 = an older PK95 Proxy. Reloaded every 60 s or when host or bot filter change.
     */
    private function loadClients(): void
    {
        $key = $this->host.'|'.($this->hideBots ? '1' : '0').'|'.intdiv(now()->getTimestamp(), 60);
        if ($this->clientFilter !== null && $this->clientsKey === $key) {
            return;
        }
        $this->clientsKey = $key;
        try {
            $response = $this->installedApp->client()->get('/api/requests/clients', array_filter([
                'range' => '24h', 'host' => $this->host, 'hide_bots' => $this->hideBots ? '1' : null,
            ], fn ($v) => $v !== '' && $v !== null));
        } catch (AppException) {
            $this->clientFilter ??= false;

            return;
        }
        if ($response->status() === 404) {
            [$this->clientFilter, $this->clients] = [false, []];

            return;
        }
        if (! $response->successful()) {
            $this->clientFilter ??= false; // unknown: keep what we knew

            return;
        }
        $this->clientFilter = true;
        // {range, from, to, computed_at, clients: [{client, count}]} (PK95 Proxy 1.3.0); a bare list is fine too
        $json = (array) $response->json();
        $this->clients = collect((array) ($json['clients'] ?? (array_is_list($json) ? $json : [])))
            ->filter(fn ($c) => is_array($c) && self::name((string) ($c['client'] ?? '')) !== '')
            ->map(fn ($c) => ['client' => self::name((string) $c['client']), 'count' => (int) ($c['count'] ?? 0)])
            ->take(100)->values()->all();
    }

    private static function name(string $name): string
    {
        return mb_substr(trim($name), 0, 200);
    }

    /**
     * @param  array<mixed>  $names
     * @return list<string>
     */
    private static function clean(array $names): array
    {
        return collect($names)->map(fn ($n) => is_string($n) ? self::name($n) : '')->filter()->unique()
            ->take(self::MAX_HIDDEN)->values()->all();
    }
}
