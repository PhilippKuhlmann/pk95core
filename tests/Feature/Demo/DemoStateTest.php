<?php

namespace Tests\Feature\Demo;

use App\Demo\Apps\AdDemo;

/**
 * The demo remembers changes until the next start: toggles, edits, deletions and new entries
 * stay visible on the following page loads instead of springing back to the sample data.
 */
class DemoStateTest extends DemoTestCase
{
    public function test_a_disabled_proxy_host_stays_disabled(): void
    {
        $this->assertTrue($this->host(1)['enabled']);

        $this->renderPage('proxy', 'hosts')->call('toggle', 1)->assertHasNoErrors();

        $this->assertFalse($this->host(1)['enabled']);
        $this->assertTrue($this->host(2)['enabled'], 'only the toggled host changes');
        $this->renderPage('proxy', 'hosts')->assertSeeHtml('aria-checked="false" aria-label="nextcloud.muster.example aktiv"');

        $this->renderPage('proxy', 'hosts')->call('toggle', 1)->assertHasNoErrors();
        $this->assertTrue($this->host(1)['enabled']);
    }

    public function test_a_deleted_host_is_gone_and_a_new_one_is_listed(): void
    {
        $api = $this->demoApp('proxy')->client();
        $count = count($api->get('/api/hosts')->json());

        $this->assertSame(204, $api->delete('/api/hosts/2')->status());
        $this->assertSame(201, $api->post('/api/hosts', ['domains' => ['neu.muster.example'], 'enabled' => true])->status());

        $hosts = collect($api->get('/api/hosts')->json());
        $this->assertCount($count, $hosts);
        $this->assertNull($hosts->firstWhere('id', 2));
        $this->assertSame(['neu.muster.example'], $hosts->firstWhere('domains', ['neu.muster.example'])['domains']);
    }

    public function test_two_new_entries_get_the_ids_they_are_listed_with(): void
    {
        $api = $this->demoApp('dns')->client();
        $a = $api->post('/api/records', ['name' => 'zeit.muster.internal', 'type' => 'A', 'value' => '192.168.10.13', 'managed_by' => 'core']);
        $aaaa = $api->post('/api/records', ['name' => 'zeit.muster.internal', 'type' => 'AAAA', 'value' => '2001:db8:4711:10::123', 'managed_by' => 'core']);

        $this->assertNotSame($a->json('id'), $aaaa->json('id'));
        $listed = collect($api->get('/api/records', ['name' => 'zeit.muster.internal'])->json())->pluck('id', 'type')->all();
        $this->assertSame(['A' => $a->json('id'), 'AAAA' => $aaaa->json('id')], array_intersect_key($listed, ['A' => 1, 'AAAA' => 1]));
    }

    public function test_settings_keep_their_saved_values(): void
    {
        $api = $this->demoApp('proxy')->client();
        $api->put('/api/waf/settings', ['use_internal_networks' => false, 'central' => ['paranoia' => 3]]);

        $settings = $api->get('/api/waf/settings')->json();
        $this->assertFalse($settings['use_internal_networks']);
        $this->assertSame(3, $settings['central']['paranoia']);
        $this->assertArrayHasKey('exceptions', $settings, 'untouched fields stay');
    }

    public function test_dns_list_ad_user_and_uptime_monitor_remember_their_switch(): void
    {
        $dns = $this->demoApp('dns')->client();
        $list = $dns->get('/api/lists')->json()[0];
        $dns->put('/api/lists/'.$list['id'], ['enabled' => ! $list['enabled']]);
        $this->assertSame(! $list['enabled'], collect($dns->get('/api/lists')->json())->firstWhere('id', $list['id'])['enabled']);

        $id = AdDemo::userId('j.weber');
        $this->renderPage('ad', 'users')->call('toggle', $id, true)->assertHasNoErrors();
        $user = collect($this->demoApp('ad')->client()->get('/api/users', ['q' => 'weber'])->json('items'))->firstWhere('id', $id);
        $this->assertFalse($user['enabled']);

        $uptime = $this->demoApp('uptime')->client();
        $monitor = array_values($uptime->get('/api/monitors')->json())[0];
        $uptime->post('/api/monitors/'.$monitor['id'].'/pause');
        $this->assertSame('paused', collect($uptime->get('/api/monitors')->json())->firstWhere('id', $monitor['id'])['status']);
        $uptime->post('/api/monitors/'.$monitor['id'].'/resume');
        $this->assertNotSame('paused', collect($uptime->get('/api/monitors')->json())->firstWhere('id', $monitor['id'])['status']);
    }

    private function host(int $id): array
    {
        return collect($this->demoApp('proxy')->client()->get('/api/hosts')->json())->firstWhere('id', $id);
    }
}
