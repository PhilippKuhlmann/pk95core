<?php

namespace Tests\Feature\Demo;

use App\Console\Commands\DemoCommand;
use App\Demo\DemoBackend;
use App\Models\User;
use App\Services\Docker\DockerClient;
use Database\Seeders\DemoSeeder;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\Facades\Http;
use Tests\TestCase;

/**
 * The demo switch: off unless PK95_DEMO is set, and then nothing leaves Core.
 */
class DemoModeTest extends TestCase
{
    use RefreshDatabase;

    protected function tearDown(): void
    {
        $this->setEnv('PK95_DEMO', '0');
        parent::tearDown();
    }

    private function setEnv(string $key, string $value): void
    {
        putenv("{$key}={$value}");
        $_ENV[$key] = $value;
        $_SERVER[$key] = $value;
    }

    /** Stub callbacks registered with Http::fake() (none in normal operation). */
    private function stubCount(): int
    {
        $property = new \ReflectionProperty(Factory::class, 'stubCallbacks');

        return count($property->getValue(Http::getFacadeRoot()));
    }

    public function test_demo_mode_is_off_by_default_and_fakes_nothing(): void
    {
        $this->assertFalse(config('pk95.demo'));
        $this->assertFalse(DemoBackend::enabled());
        $this->assertSame(0, $this->stubCount());
    }

    public function test_pk95_demo_switches_it_on(): void
    {
        foreach (['1' => true, 'on' => true, 'yes' => true, 'true' => true, '0' => false, '' => false, 'off' => false] as $value => $on) {
            $this->setEnv('PK95_DEMO', (string) $value);
            $this->refreshApplication();
            $this->assertSame($on, config('pk95.demo'), "PK95_DEMO={$value}");
            $this->assertSame($on ? 1 : 0, $this->stubCount(), "PK95_DEMO={$value}");
        }
    }

    public function test_in_demo_mode_docker_runs_and_nothing_leaves_core(): void
    {
        $this->setEnv('PK95_DEMO', '1');
        $this->refreshApplication();

        $docker = app(DockerClient::class);
        $this->assertTrue($docker->available());
        $this->assertTrue($docker->inspectContainer('pk95-proxy')['State']['Running']);

        $response = Http::get('https://ghcr.io/v2/philippkuhlmann/pk95-proxy/tags/list');
        $this->assertSame(404, $response->status());
    }

    public function test_demo_account_logs_in_and_login_page_names_it(): void
    {
        config(['pk95.demo' => true, 'pk95.demo_writable' => true, 'pk95.catalog_dir' => base_path('catalog')]);
        $this->withoutVite();
        DemoBackend::install();
        $this->seed(DemoSeeder::class);
        config(['pk95.demo_writable' => false]);

        $this->get('/login')->assertOk()->assertSee('Demo-Modus')->assertSee(DemoSeeder::PASSWORD);
        $this->post('/login', ['username' => DemoSeeder::USERNAME, 'password' => DemoSeeder::PASSWORD])
            ->assertRedirect('/');
        $this->assertAuthenticated();
    }

    public function test_login_page_has_no_demo_hint_in_normal_operation(): void
    {
        $this->withoutVite();
        User::factory()->create();

        $this->get('/login')->assertOk()->assertDontSee('Demo-Modus');
    }

    public function test_demo_environment_lives_in_its_own_directory(): void
    {
        $dir = sys_get_temp_dir().'/pk95-demo-'.bin2hex(random_bytes(4));
        $env = DemoCommand::environment($dir, 'http://127.0.0.1:18099');

        $this->assertSame('1', $env['PK95_DEMO']);
        $this->assertSame($dir.'/database.sqlite', $env['DB_DATABASE']);
        $this->assertFileExists($dir.'/database.sqlite');
        $this->assertStringStartsWith('base64:', $env['APP_KEY']);
        $this->assertSame($env['APP_KEY'], DemoCommand::environment($dir, 'http://127.0.0.1:18099')['APP_KEY'], 'key is kept between starts');

        array_map('unlink', glob($dir.'/*.*') ?: []);
        @rmdir($dir.'/data');
        @rmdir($dir);
    }
}
