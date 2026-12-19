<?php

namespace Tests\Feature;

use App\Livewire\Settings\Index;
use App\Models\User;
use App\Support\Settings;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\Hash;
use Illuminate\Testing\TestResponse;
use Livewire\Livewire;

/** Signing out after some time without use (Support\IdleLogout, Http\Middleware\EndIdleSession). */
class IdleLogoutTest extends FeatureTestCase
{
    private function login(bool $remember = false): TestResponse
    {
        User::query()->firstOrCreate(['username' => 'idle'], ['password' => Hash::make('long-enough-1')]);
        $response = $this->post('/login', ['username' => 'idle', 'password' => 'long-enough-1'] + ($remember ? ['remember' => '1'] : []))
            ->assertRedirect('/');
        $this->nextRequest();

        return $response;
    }

    /** Like a browser: send the session cookie, and no user left over in the guard. */
    private function nextRequest(): void
    {
        $this->withCookie(config('session.cookie'), session()->getId());
        Auth::forgetGuards();
    }

    private function open(string $url = '/settings'): TestResponse
    {
        $response = $this->get($url);
        $this->nextRequest();

        return $response;
    }

    private function poll(): TestResponse
    {
        $response = $this->withCredentials()->withHeaders(['X-Livewire' => '1'])->postJson(route('default-livewire.update'), ['components' => []]);
        $this->flushHeaders();
        $this->nextRequest();

        return $response;
    }

    public function test_an_unused_browser_is_signed_out_and_returns_to_its_page(): void
    {
        $this->login();
        $this->open()->assertOk()->assertSee('data-idle="60"', false);

        $this->travel(59)->minutes();
        $this->open()->assertOk(); // opening a page counts
        $this->travel(59)->minutes();
        $this->open()->assertOk();

        $this->travel(60)->minutes();
        $this->open()->assertRedirect(route('login'));
        $this->get('/login')->assertOk()->assertSee('länger nicht bedient');
        $this->get('/login')->assertDontSee('länger nicht bedient'); // said once
        $this->post('/login', ['username' => 'idle', 'password' => 'long-enough-1'])->assertRedirect('/settings');
    }

    public function test_polling_does_not_count_but_the_report_of_the_browser_does(): void
    {
        $this->login();
        $this->open()->assertOk();
        for ($i = 0; $i < 5; $i++) {
            $this->travel(10)->minutes();
            $this->poll();
            $this->assertAuthenticated();
            $this->nextRequest();
        }
        $this->post('/activity')->assertNoContent();
        $this->nextRequest();

        for ($i = 0; $i < 5; $i++) {
            $this->travel(10)->minutes();
            $this->poll();
            $this->assertAuthenticated();
            $this->nextRequest();
        }
        $this->travel(10)->minutes();
        $this->poll();
        $this->assertGuest();
    }

    public function test_remembered_browsers_stay_signed_in(): void
    {
        $name = Auth::guard('web')->getRecallerName();
        $cookie = $this->login(remember: true)->getCookie($name)->getValue();
        $this->withCookie($name, $cookie);

        $this->open()->assertOk()->assertSee('data-idle="0"', false);
        $this->travel(10)->hours();
        $this->open()->assertOk();

        // a cookie from before a password change does not
        User::query()->where('username', 'idle')->first()->forceFill(['remember_token' => 'another'])->save();
        $this->open()->assertOk()->assertSee('data-idle="60"', false);
        $this->travel(1)->hours();
        $this->open()->assertRedirect(route('login'));
    }

    public function test_signing_out_an_idle_browser_keeps_the_other_devices(): void
    {
        $this->login(remember: true);
        $token = User::query()->where('username', 'idle')->value('remember_token');

        $this->post('/logout/idle')->assertNoContent();
        $this->assertGuest();
        $this->assertSame($token, User::query()->where('username', 'idle')->value('remember_token'));
        $this->post('/logout/idle')->assertNoContent(); // another tab was faster
        $this->post('/activity')->assertRedirect(route('login'));
    }

    public function test_the_time_is_a_setting(): void
    {
        $this->login();
        $this->actingAs(User::query()->where('username', 'idle')->first());
        Livewire::test(Index::class)->assertSet('idleMinutes', 60)
            ->assertSee(['Nach 15 Minuten', 'Nach 1 Stunde', 'Nach 12 Stunden', 'Nie'])
            ->set('idleMinutes', '7')->call('save')->assertHasErrors('idleMinutes')
            ->set('idleMinutes', '0')->call('save')->assertHasNoErrors()->assertDispatched('idle-changed', minutes: 0);
        $this->assertSame(0, Settings::get('idle_logout_minutes'));

        $this->open()->assertOk()->assertSee('data-idle="0"', false);
        $this->travel(10)->hours();
        $this->open()->assertOk();
    }

    public function test_off_in_the_demo(): void
    {
        config(['pk95.demo' => true]);
        $this->login();
        $this->open()->assertOk()->assertSee('data-idle="0"', false);
    }
}
