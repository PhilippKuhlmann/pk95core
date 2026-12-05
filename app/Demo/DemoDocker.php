<?php

namespace App\Demo;

use GuzzleHttp\Promise\PromiseInterface;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;

/**
 * Docker Engine API in demo mode: every container exists and runs, images are present, pulls
 * and helper containers succeed. Stateless - starting, stopping or removing changes nothing,
 * the demo always shows the same running installation.
 */
class DemoDocker
{
    public function respond(Request $request): PromiseInterface
    {
        $parts = parse_url($request->url());
        $path = (string) preg_replace('#^/v[\d.]+#', '', (string) ($parts['path'] ?? '/'));
        $method = strtoupper($request->method());
        $segments = explode('/', trim($path, '/'));

        return match (true) {
            $path === '/_ping' => Http::response('OK'),
            $path === '/version' => Http::response(['Version' => '28.1.1', 'ApiVersion' => '1.49', 'Os' => 'linux', 'Arch' => 'amd64']),
            $method === 'POST' && $path === '/images/create' => Http::response('{"status":"Pulling"}'."\n".'{"status":"Image is up to date"}'),
            $segments[0] === 'images' => Http::response($this->image(urldecode($segments[1] ?? ''))),
            in_array($segments[0], ['networks', 'volumes'], true) => $method === 'DELETE'
                ? Http::response('', 204)
                : Http::response(['Name' => urldecode($segments[1] ?? 'pk95')], $method === 'POST' ? 201 : 200),
            $segments[0] === 'containers' => $this->container($method, $segments),
            default => Http::response(['message' => 'ok'], 200),
        };
    }

    /**
     * @param  list<string>  $segments
     */
    private function container(string $method, array $segments): PromiseInterface
    {
        $ref = urldecode($segments[1] ?? '');
        $action = $segments[2] ?? null;

        if ($ref === 'json') {
            return Http::response([]);
        }
        if ($method === 'POST' && $ref === 'create') {
            return Http::response(['Id' => 'demo-'.bin2hex(random_bytes(6))], 201);
        }
        if ($method === 'DELETE') {
            return Http::response('', 204);
        }

        return match ($action) {
            'json' => Http::response($this->inspect($ref)),
            'wait' => Http::response(['StatusCode' => 0]),
            'logs' => Http::response($this->logs($ref)),
            default => Http::response('', 204),
        };
    }

    /**
     * @return array<string, mixed>
     */
    private function inspect(string $ref): array
    {
        $name = str_starts_with($ref, 'demo-') ? 'pk95-helper' : $ref;
        $image = $name === 'pk95core' ? 'ghcr.io/philippkuhlmann/pk95core:latest' : 'ghcr.io/philippkuhlmann/'.$name.':latest';

        return [
            'Id' => hash('sha256', $name),
            'Name' => '/'.$name,
            'Image' => 'sha256:'.hash('sha256', $image),
            'RestartCount' => 0,
            'Created' => now()->subDays(12)->toIso8601ZuluString(),
            'State' => [
                'Status' => 'running', 'Running' => true, 'Restarting' => false, 'ExitCode' => 0,
                'StartedAt' => now()->subDays(3)->subHours(4)->toIso8601ZuluString(),
            ],
            'Config' => [
                'Image' => $image,
                'Labels' => ['pk95.managed' => '1', 'com.docker.compose.project' => 'pk95'],
            ],
            'HostConfig' => ['NetworkMode' => 'pk95', 'PortBindings' => [], 'Mounts' => []],
            'Mounts' => [],
        ];
    }

    /**
     * @return array<string, mixed>
     */
    private function image(string $ref): array
    {
        [$repo] = explode(':', $ref, 2);

        return [
            'Id' => 'sha256:'.hash('sha256', $ref),
            'RepoDigests' => [$repo.'@sha256:'.hash('sha256', 'digest '.$ref)],
            'Created' => now()->subDays(9)->toIso8601ZuluString(),
            'Config' => ['Labels' => ['org.opencontainers.image.version' => '1.0.0']],
        ];
    }

    /** Container log lines in Docker's multiplexed frame format. */
    private function logs(string $ref): string
    {
        $lines = [
            [1, 'starting '.$ref.' (demo)'],
            [1, 'core mode: token accepted, manifest served'],
            [1, 'listening on :8080'],
            [1, 'GET /core/health 200 0.4ms'],
            [2, 'warn: running in demo mode, no real backend'],
            [1, 'GET /core/manifest 200 1.1ms'],
        ];
        $out = '';
        foreach ($lines as $i => [$stream, $text]) {
            $payload = now()->subMinutes(30 - $i * 5)->format('Y-m-d\TH:i:s.u\Z').' '.$text."\n";
            $out .= chr($stream)."\0\0\0".pack('N', strlen($payload)).$payload;
        }

        return $out;
    }
}
