<?php

namespace Tests\Feature\Demo;

use App\Demo\DemoLock;
use App\Http\Controllers\Auth\LoginController;
use App\Livewire\Apps;
use App\Livewire\Notifications;
use App\Livewire\Settings as SettingsPages;
use App\Models\InstalledApp;
use App\Models\User;
use Database\Seeders\DemoSeeder;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\File;
use Illuminate\Support\Facades\Hash;
use Illuminate\Support\Facades\Route;
use Illuminate\Support\Sleep;
use Livewire\Component;
use Livewire\Livewire;
use ReflectionClass;
use ReflectionMethod;

/** Visitors of the demo look at everything and change nothing (App\Demo\DemoLock). */
class DemoReadOnlyTest extends DemoTestCase
{
    protected function setUp(): void
    {
        parent::setUp();
        config(['pk95.demo_writable' => false]);
        DemoLock::install();
    }

    /** Everything a visitor could change, without sessions and the cache of computed values. */
    private function data(): string
    {
        return json_encode(array_map(
            fn (string $table) => DB::table($table)->get(),
            ['users', 'passkeys', 'settings', 'installed_apps', 'app_links', 'notification_channels', 'app_events', 'backups'],
        )).json_encode(DB::table('cache')->where('key', 'like', '%pk95-demo-state%')->get());
    }

    public function test_every_write_route_is_refused(): void
    {
        $before = $this->data();
        $checked = 0;
        foreach (Route::getRoutes() as $route) {
            $method = collect($route->methods())->first(fn ($m) => ! in_array($m, ['GET', 'HEAD', 'OPTIONS'], true));
            if ($method === null || ! in_array('web', $route->gatherMiddleware(), true) || in_array($route->getName(), DemoLock::ROUTES, true)) {
                continue;
            }
            $this->json($method, preg_replace('/\{[^}]+\}/', '1', $route->uri()))
                ->assertStatus(403)->assertExactJson(['error' => DemoLock::MESSAGE]);
            $checked++;
        }
        $this->assertGreaterThanOrEqual(5, $checked);
        $this->getJson(route('passkey.registration-options'))->assertStatus(403);
        $this->assertSame($before, $this->data());
    }

    public function test_the_password_stays_and_the_page_says_why(): void
    {
        $this->from(route('profile.edit'))
            ->post(route('profile.update'), ['current' => 'pk95-demo-2026', 'password' => 'ein-neues-passwort', 'password2' => 'ein-neues-passwort'])
            ->assertRedirect(route('profile.edit'))->assertSessionHas('error', DemoLock::MESSAGE);

        $this->assertTrue(Hash::check('pk95-demo-2026', User::query()->firstOrFail()->password));
    }

    public function test_every_action_of_cores_pages_is_locked_unless_allowed(): void
    {
        $before = $this->data();
        $checked = 0;
        foreach (File::allFiles(app_path('Livewire')) as $file) {
            $class = 'App\\Livewire\\'.str_replace(['/', '.php'], ['\\', ''], $file->getRelativePathname());
            if (! is_subclass_of($class, Component::class) || (new ReflectionClass($class))->isAbstract()) {
                continue;
            }
            $allowed = DemoLock::ACTIONS[$class] ?? [];
            foreach ((new ReflectionClass($class))->getMethods(ReflectionMethod::IS_PUBLIC) as $method) {
                $name = $method->getName();
                if ($method->getDeclaringClass()->getName() !== $class || $method->isStatic()
                    || in_array($name, [...$allowed, 'mount', 'render', 'placeholder'], true) || str_starts_with($name, 'updated')) {
                    continue;
                }
                $params = $class === Apps\Show::class ? ['installedApp' => $this->demoApp('dns')] : [];
                Livewire::test($class, $params)->call($name)->assertDispatched('notice', kind: 'error', text: DemoLock::MESSAGE);
                $checked++;
            }
        }
        $this->assertGreaterThan(25, $checked);
        $this->assertSame($before, $this->data());
    }

    public function test_settings_saved_on_change_spring_back(): void
    {
        $before = $this->data();
        $policy = InstalledApp::query()->where('app_id', 'dns')->value('update_policy');
        $other = collect(InstalledApp::UPDATE_POLICIES)->keys()->first(fn ($p) => $p !== $policy);

        $updates = Livewire::test(SettingsPages\Updates::class);
        $core = $updates->get('corePolicy');
        $updates->set('policyOf.dns', $other)->assertSet('policyOf.dns', $policy)
            ->set('corePolicy', 'something')->assertSet('corePolicy', $core)
            ->assertDispatched('notice', kind: 'error', text: DemoLock::MESSAGE);
        Livewire::test(Apps\Show::class, ['installedApp' => $this->demoApp('dns')])
            ->set('updatePolicy', $other)->assertSet('updatePolicy', $policy)
            ->set('autoBackup', false)->set('autoBackup', true);

        $this->assertSame($before, $this->data());
    }

    /** A new "saved on change" handler in Core's pages has to ask DemoLock, the hook does not see it. */
    public function test_every_change_handler_of_cores_pages_asks_the_lock(): void
    {
        foreach (File::allFiles(app_path('Livewire')) as $file) {
            $handlers = preg_match_all('/function updated\w*\(/', $file->getContents());
            $this->assertSame($handlers, substr_count($file->getContents(), 'DemoLock::refuses($this)'), $file->getRelativePathname());
        }
    }

    public function test_module_pages_show_the_refusal_and_change_nothing(): void
    {
        $before = $this->data();
        $refused = fn ($page) => $page->assertDispatched('notice', kind: 'error', text: DemoLock::MESSAGE);

        $refused($this->renderPage('proxy', 'hosts')->call('toggle', 1));
        $refused($this->renderPage('uptime', 'monitors')->call('pause', 'router'));
        $refused($this->renderPage('uptime', 'status-pages')->set('publicUrl', 'https://status.example.com')->call('savePublicUrl'));
        $refused($this->renderPage('uptime', 'status-pages')->call('setupPublic'));
        $refused($this->renderPage('dns', 'settings')->call('save', 'upstreams'));
        $refused($this->renderPage('proxy', 'log')->call('hideClient', 'Firefox'));

        $this->assertSame($before, $this->data());
    }

    public function test_every_write_to_an_app_api_is_refused_except_tests(): void
    {
        $dns = $this->demoApp('dns')->client();
        foreach (['post', 'put', 'delete'] as $method) {
            $answer = $dns->{$method}('/api/records/1');
            $this->assertSame([403, DemoLock::MESSAGE], [$answer->status(), $answer->json('error')]);
        }
        $this->assertTrue($dns->post('/api/upstreams/test', ['upstreams' => ['1.1.1.1']])->successful());
        $this->renderPage('time', 'sources')->call('test', 1)->assertNotDispatched('notice', kind: 'error');
    }

    public function test_looking_around_still_works(): void
    {
        $channel = DB::table('notification_channels')->value('id');
        Livewire::test(Notifications\Index::class)->call('edit', $channel)->assertSet('editing', (string) $channel)
            ->call('cancel')->assertSet('editing', null)->call('create')->assertSet('editing', 'new');
        foreach (['dashboard', 'events.index', 'notifications.index', 'settings', 'settings.updates', 'automation', 'apps.index', 'profile.edit'] as $route) {
            $this->get(route($route))->assertOk()->assertSee('Speichern und Ändern ist gesperrt');
        }
        $this->renderPage('proxapps', 'dashboard');
        $this->renderPage('proxy', 'hosts')->call('edit', 1)->assertHasNoErrors();
    }

    public function test_a_visitor_with_wrong_passwords_does_not_lock_out_the_others(): void
    {
        $this->assertSame(['limited' => true, 'other' => true], $this->loginsFromTwoAddresses());
    }

    public function test_outside_the_demo_the_login_limit_counts_the_user_name_too(): void
    {
        config(['pk95.demo' => false]);
        $this->assertSame(['limited' => true, 'other' => false], $this->loginsFromTwoAddresses());
    }

    /** @return array{limited: bool, other: bool} the first address is refused, the second one gets in */
    private function loginsFromTwoAddresses(): array
    {
        Sleep::fake();
        auth()->logout();
        $login = fn (string $ip, string $password) => $this->withServerVariables(['REMOTE_ADDR' => $ip])
            ->post('/login', ['username' => DemoSeeder::USERNAME, 'password' => $password]);
        for ($i = 0; $i < LoginController::MAX_ATTEMPTS; $i++) {
            $login('192.0.2.1', 'falsch');
        }
        $login('192.0.2.1', DemoSeeder::PASSWORD);
        $limited = auth()->guest();
        $login('192.0.2.2', DemoSeeder::PASSWORD);

        return ['limited' => $limited, 'other' => auth()->check()];
    }

    public function test_outside_the_demo_nothing_is_locked(): void
    {
        config(['pk95.demo' => false]);
        $this->assertFalse(DemoLock::active());
        $this->from(route('profile.edit'))->post(route('profile.update'), ['current' => 'x'])->assertSessionMissing('error');
    }
}
