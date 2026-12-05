<?php

namespace App\Demo\Apps;

use GuzzleHttp\Promise\PromiseInterface;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Carbon;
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
            $method === 'GET' => $this->get($path, $query),
            default => $this->write($method, $path, (array) $request->data()),
        };

        return match (true) {
            $answer instanceof PromiseInterface => $answer,
            $answer === null => Http::response(['error' => 'Nicht gefunden (Demo).'], 404),
            default => Http::response($answer),
        };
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
