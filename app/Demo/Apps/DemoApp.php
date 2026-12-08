<?php

namespace App\Demo\Apps;

use GuzzleHttp\Promise\PromiseInterface;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Random\Engine\Mt19937;
use Random\Randomizer;

/**
 * Stand-in for one app's API in demo mode (App\Demo\DemoBackend). Answers the protocol
 * endpoints itself (/core/health, /core/manifest, /core/backup/prepare); a subclass answers
 * the GETs of its module pages in get() and may answer writes in write().
 *
 * get()/write() return: an array or scalar (sent as JSON with HTTP 200), a PromiseInterface
 * (sent as it is, e.g. Http::response('', 204)) or null (404 {error}).
 *
 * Sample data are made up (Muster GmbH, example.de, 192.168.10.x) and stable between page
 * loads: use self::rng() instead of rand(), so charts and screenshots do not flicker.
 */
abstract class DemoApp
{
    /** Manifest the app reports (app protocol v1), menu keys = the module's pages(). */
    abstract public function manifest(): array;

    /**
     * @param  array<string, mixed>  $query
     */
    abstract protected function get(string $path, array $query): mixed;

    /**
     * POST/PUT/PATCH/DELETE. Default: success without changing anything.
     *
     * @param  array<string, mixed>  $body
     */
    protected function write(string $method, string $path, array $body): mixed
    {
        return ['ok' => true];
    }

    public function respond(Request $request): PromiseInterface
    {
        $parts = parse_url($request->url());
        $path = '/'.ltrim((string) ($parts['path'] ?? '/'), '/');
        $query = self::parseQuery((string) ($parts['query'] ?? ''));
        $method = strtoupper($request->method());

        $answer = match (true) {
            $path === '/core/health' => ['ok' => true],
            $path === '/core/manifest' => $this->manifest(),
            $path === '/core/backup/prepare' => Http::response('', 204),
            $method === 'GET' => $this->recall(rawurldecode($path), $this->get($path, $query)),
            default => $this->write($method, $path, $body = (array) $request->data()),
        };

        $response = match (true) {
            $answer instanceof PromiseInterface => $answer,
            $answer === null => Http::response(['error' => 'Nicht gefunden (Demo).'], 404),
            default => Http::response($answer),
        };
        if ($method !== 'GET' && ! str_starts_with($path, '/core/')) {
            $response = $this->remember($method, rawurldecode($path), $body ?? [], $response);
        }

        return $response;
    }

    // ---- remembered changes ------------------------------------------------------------
    //
    // The sample data are generated on every request, so a write would change nothing visible.
    // Successful writes are kept in the cache instead (in the demo: the database, created anew
    // on every start) and laid over the answers of later GETs:
    //   PUT/PATCH <path>      → its fields replace those of <path> and of the item <path>
    //                           in a list answer (GET /api/hosts gets PUT /api/hosts/3),
    //   DELETE <path>         → the item leaves lists, GET <path> answers 404,
    //   POST <path> (201)     → the returned object is added to the list of GET <path>,
    //   actionChanges()       → what an action endpoint (…/pause) changes on another path.

    /** Cache key of this app's remembered changes. */
    private function stateKey(): string
    {
        return 'pk95-demo-state:'.static::class;
    }

    /** @return array{put: array<string, array<string, mixed>>, deleted: array<string, true>, created: array<string, list<array<string, mixed>>>} */
    private function state(): array
    {
        return (array) Cache::get($this->stateKey()) + ['put' => [], 'deleted' => [], 'created' => []];
    }

    /**
     * What an action endpoint changes, as [path of the changed object, fields]; null when the
     * write at $path is not such an action. Example: POST /api/monitors/web/pause →
     * ['/api/monitors/web', ['status' => 'paused']].
     *
     * @param  array<string, mixed>  $body
     * @return array{0: string, 1: array<string, mixed>}|null
     */
    protected function actionChanges(string $method, string $path, array $body): ?array
    {
        return null;
    }

    /**
     * The fields remembered for $path from earlier PUT/PATCH writes (and actions), for answers
     * that depend on another path (a status that reflects a changed setting).
     *
     * @return array<string, mixed>
     */
    protected function remembered(string $path): array
    {
        return (array) ($this->state()['put'][$path] ?? []);
    }

    /**
     * Keep a successful write for later GETs. Returns the answer to give: a created item whose
     * demo id was taken already gets the unique id it is remembered with.
     */
    private function remember(string $method, string $path, array $body, PromiseInterface $response): PromiseInterface
    {
        $result = $response->wait();
        $status = $result->getStatusCode();
        if ($status >= 400) {
            return $response;
        }
        $state = $this->state();
        $action = $this->actionChanges($method, $path, $body);

        if ($action !== null) {
            [$target, $changes] = $action;
            $state['put'][$target] = self::merge($state['put'][$target] ?? [], $changes);
        } elseif ($method === 'DELETE') {
            $state['deleted'][$path] = true;
            unset($state['put'][$path]);
        } elseif ($method === 'PUT' || $method === 'PATCH') {
            if ($body === [] || array_is_list($body)) {
                return $response;
            }
            $state['put'][$path] = self::merge($state['put'][$path] ?? [], $body);
            unset($state['deleted'][$path]);
        } elseif ($method === 'POST' && $status === 201) {
            $item = json_decode((string) $result->getBody(), true);
            if (! is_array($item) || self::itemId($item) === null) {
                return $response;
            }
            // a demo answer may hand out the same id twice: make it unique within the list
            $key = array_key_exists('id', $item) ? 'id' : 'name';
            $taken = array_map(fn ($i) => (string) self::itemId($i), $state['created'][$path] ?? []);
            $renamed = false;
            while (in_array((string) self::itemId($item), $taken, true)) {
                $item[$key] = is_int($item[$key]) ? $item[$key] + 1 : $item[$key].'-2';
                $renamed = true;
            }
            $state['created'][$path][] = $item;
            if ($renamed) {
                $response = Http::response($item, 201);
            }
        } else {
            return $response;
        }

        Cache::forever($this->stateKey(), $state);

        return $response;
    }

    /** Lay the remembered changes over a GET answer. */
    private function recall(string $path, mixed $answer): mixed
    {
        if (! is_array($answer)) {
            return $answer;
        }
        $state = $this->state();
        if ($state['put'] === [] && $state['deleted'] === [] && $state['created'] === []) {
            return $answer;
        }
        if (isset($state['deleted'][$path])) {
            return null;
        }
        if (! array_is_list($answer) && isset($state['put'][$path])) {
            $answer = self::merge($answer, $state['put'][$path]);
        }

        // item paths: below the GET path, and below /api/<last segment> for lists that are
        // read nested but written flat (GET /api/zones/5/records, PUT /api/records/12)
        $bases = array_unique([$path, '/api/'.basename($path)]);
        $items = function (array $list, bool $addCreated) use ($state, $path, $bases): array {
            $out = [];
            foreach ($list as $item) {
                $id = is_array($item) ? self::itemId($item) : null;
                if ($id === null) {
                    $out[] = $item;

                    continue;
                }
                foreach ($bases as $base) {
                    if (isset($state['deleted'][$base.'/'.$id])) {
                        continue 2;
                    }
                    if (isset($state['put'][$base.'/'.$id])) {
                        $item = self::merge($item, $state['put'][$base.'/'.$id]);
                    }
                }
                $out[] = $item;
            }
            if ($addCreated) {
                $ids = array_map(fn ($i) => is_array($i) ? (string) self::itemId($i) : '', $out);
                foreach ($state['created'][$path] ?? [] as $new) {
                    $id = (string) self::itemId($new);
                    if (! in_array($id, $ids, true) && ! isset($state['deleted'][$path.'/'.$id])) {
                        $out[] = self::merge($new, $state['put'][$path.'/'.$id] ?? []);
                    }
                }
            }

            return $out;
        };

        if (array_is_list($answer)) {
            return $items($answer, true);
        }
        // {"web": {"id": "web", …}, …}: items keyed by their id
        $keyed = true;
        foreach ($answer as $k => $v) {
            $keyed = $keyed && is_array($v) && self::itemId($v) === (string) $k;
        }
        if ($keyed) {
            $out = [];
            foreach ($items(array_values($answer), true) as $item) {
                $out[self::itemId($item)] = $item;
            }

            return $out;
        }
        // {"hosts": [...], "total": 3}: the lists of items one level down
        $first = true;
        foreach ($answer as $key => $value) {
            if (is_array($value) && $value !== [] && array_is_list($value) && is_array($value[0]) && self::itemId($value[0]) !== null) {
                $answer[$key] = $items($value, $first);
                $first = false;
            }
        }

        return $answer;
    }

    /** Id of a list item: "id", else "name" (shares, groups). */
    private static function itemId(array $item): ?string
    {
        foreach (['id', 'name'] as $key) {
            if (isset($item[$key]) && (is_int($item[$key]) || is_string($item[$key])) && $item[$key] !== '') {
                return (string) $item[$key];
            }
        }

        return null;
    }

    /** Objects merge key by key (recursively), lists and values are replaced. */
    private static function merge(array $base, array $changes): array
    {
        foreach ($changes as $key => $value) {
            $base[$key] = is_array($value) && ! array_is_list($value) && is_array($base[$key] ?? null) && ! array_is_list($base[$key])
                ? self::merge($base[$key], $value)
                : $value;
        }

        return $base;
    }

    /**
     * Query string → array; repeated keys (a=1&a=2) become a list, as the apps read them.
     *
     * @return array<string, mixed>
     */
    public static function parseQuery(string $query): array
    {
        $out = [];
        foreach (explode('&', $query) as $pair) {
            if ($pair === '') {
                continue;
            }
            [$key, $value] = array_pad(explode('=', $pair, 2), 2, '');
            $key = urldecode($key);
            $value = urldecode($value);
            $key = str_ends_with($key, '[]') ? substr($key, 0, -2) : $key;
            if (array_key_exists($key, $out)) {
                $out[$key] = array_merge((array) $out[$key], [$value]);
            } else {
                $out[$key] = $value;
            }
        }

        return $out;
    }

    // ---- helpers for subclasses ------------------------------------------------------

    /** A deterministic random generator for a key: same key, same numbers on every load. */
    protected static function rng(string $key): Randomizer
    {
        return new Randomizer(new Mt19937(crc32($key)));
    }

    /** ISO 8601 (UTC) of now minus the given seconds. */
    protected static function ago(int $seconds): string
    {
        return Carbon::now('UTC')->subSeconds($seconds)->toIso8601ZuluString();
    }

    /** Unix timestamp of now minus the given seconds. */
    protected static function agoTs(int $seconds): int
    {
        return Carbon::now('UTC')->subSeconds($seconds)->getTimestamp();
    }

    /** 201 with a body, for creating writes that return the new object. */
    protected static function created(array $body): PromiseInterface
    {
        return Http::response($body, 201);
    }

    protected static function noContent(): PromiseInterface
    {
        return Http::response('', 204);
    }
}
